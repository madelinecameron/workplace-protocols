// Run with: node --test clients/typescript/workplace_protocols.test.ts
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import {
  MalformedReferenceError,
  VERSION,
  WorkRefGenerationError,
  fromAttributes,
  inheritOrNew,
  newWorkRef,
  toAttributes,
  validateRef,
} from "./workplace_protocols.ts";

interface Case {
  name: string;
  valid: boolean;
  field?: string;
  input: Record<string, string>;
}

const WORK_REF = /^work:[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;

function loadCases(): Case[] {
  const url = new URL("../../protocol/testdata/correlation_cases.json", import.meta.url);
  const doc = JSON.parse(readFileSync(url, "utf8"));
  assert.equal(doc.version, VERSION);
  return doc.cases;
}

function fieldOf(fn: () => unknown): string | undefined {
  try {
    fn();
  } catch (e) {
    assert.ok(e instanceof MalformedReferenceError, String(e));
    return e.field;
  }
  assert.fail("no error thrown");
}

test("fixture cases", async (t) => {
  const cases = loadCases();
  assert.equal(cases.length, 26);
  for (const tc of cases) {
    await t.test(tc.name, () => {
      if (tc.valid) {
        const c = fromAttributes(tc.input);
        assert.deepEqual(toAttributes(c), tc.input);
        assert.deepEqual(JSON.parse(JSON.stringify(toAttributes(c))), tc.input);
        assert.deepEqual(fromAttributes(toAttributes(c)), c);
      } else {
        assert.equal(fieldOf(() => fromAttributes(tc.input)), tc.field);
      }
    });
  }
});

test("inheritOrNew never mints for a malformed root", (t) => {
  const mint = t.mock.method(globalThis.crypto, "randomUUID");
  for (const tc of loadCases()) {
    const root = tc.input.correlationid;
    if (!root) continue;
    if (tc.field === "correlationid") {
      assert.equal(fieldOf(() => inheritOrNew(root)), "correlationid", tc.name);
    } else {
      assert.equal(inheritOrNew(root), root, tc.name);
    }
  }
  assert.equal(mint.mock.callCount(), 0);
});

test("multibyte references are limited to 255 UTF-8 bytes", () => {
  validateRef("work:" + "é".repeat(125)); // 255 bytes, 130 characters
  for (const ref of ["work:" + "é".repeat(125) + "a", "work:" + "€".repeat(84)]) {
    assert.throws(() => validateRef(ref), MalformedReferenceError);
  }
  const session = "s:" + "ü".repeat(127);
  assert.equal(fieldOf(() => fromAttributes({ correlationid: "mail:thread/42", sessionid: session })), "sessionid");
});

test("unrelated keys are dropped", () => {
  const c = fromAttributes({
    correlationid: "mail:thread/42",
    causationid: "mail:message/7",
    traceparent: "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01",
    type: "mail.message.sent",
  });
  assert.deepEqual(toAttributes(c), { correlationid: "mail:thread/42", causationid: "mail:message/7" });
});

test("missing fields", () => {
  assert.equal(fieldOf(() => fromAttributes({})), "correlationid");
  const c = fromAttributes({ correlationid: "operator:482", causationid: "", sessionid: "" });
  assert.deepEqual(toAttributes(c), { correlationid: "operator:482" });
});

test("errors do not echo input", () => {
  assert.throws(
    () => fromAttributes({ correlationid: "secret-ish value" }),
    (e: Error) => !e.message.includes("secret-ish"),
  );
});

test("new roots are distinct UUIDv4 work references", () => {
  const refs = [inheritOrNew(), inheritOrNew(""), inheritOrNew(null), newWorkRef()];
  assert.equal(new Set(refs).size, refs.length);
  for (const ref of refs) {
    assert.match(ref, WORK_REF); // version nibble 4, variant 8-b
    validateRef(ref);
  }
});

test("replays operator and mail roots", () => {
  for (const root of ["operator:482", "operator:root/run-0001", "mail:thread/42", "mail.archive:thread/42"]) {
    assert.equal(inheritOrNew(root), root);
  }
});

test("generation errors are distinct", (t) => {
  t.mock.method(globalThis.crypto, "randomUUID", () => {
    throw new Error("no entropy");
  });
  assert.throws(() => newWorkRef(), WorkRefGenerationError);
  assert.throws(() => inheritOrNew(), (e: Error) => !(e instanceof MalformedReferenceError));
  assert.equal(inheritOrNew("mail:thread/42"), "mail:thread/42");
});
