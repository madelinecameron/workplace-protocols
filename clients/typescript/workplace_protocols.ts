// Correlation references for protocol v2, matching the Go package protocol.
// Dependency-free; runs directly under Node's type stripping (Node 22.18+)
// and uses the Web Crypto randomUUID for new work references.

export const VERSION = "2";
export const MAX_REF_BYTES = 255;

export type Field = "correlationid" | "causationid" | "sessionid";

/** correlationid is the fixed root of an objective; causationid and
 * sessionid are optional, and an empty string counts as absent. */
export interface Correlation {
  correlationid: string;
  causationid?: string;
  sessionid?: string;
}

const NAMESPACE = /^[a-z][a-z0-9_-]*(\.[a-z][a-z0-9_-]*)*$/;
const WHITESPACE = /[ \t\r\n]/;
const encoder = new TextEncoder();

/** A supplied reference is not a valid namespaced reference. field names the
 * rejected attribute, or is undefined for a bare validateRef call. The message
 * never includes the rejected value. */
export class MalformedReferenceError extends Error {
  readonly field: Field | undefined;
  constructor(field?: Field, reason = "malformed reference") {
    super(field ? `${field}: ${reason}` : reason);
    this.name = "MalformedReferenceError";
    this.field = field;
  }
}

/** The runtime could not generate a random UUID for a new work reference. */
export class WorkRefGenerationError extends Error {
  constructor(options?: { cause?: unknown }) {
    super("cannot generate a work reference", options);
    this.name = "WorkRefGenerationError";
  }
}

/** Throws MalformedReferenceError unless ref is "namespace:value" with a
 * lower-case dotted namespace, a non-empty value without whitespace and at
 * most 255 UTF-8 bytes in total. */
export function validateRef(ref: string): void {
  const i = ref.indexOf(":");
  if (
    i < 0 ||
    encoder.encode(ref).length > MAX_REF_BYTES ||
    !NAMESPACE.test(ref.slice(0, i)) ||
    i === ref.length - 1 ||
    WHITESPACE.test(ref.slice(i + 1))
  ) {
    throw new MalformedReferenceError();
  }
}

function check(field: Field, ref: string): void {
  try {
    validateRef(ref);
  } catch {
    throw new MalformedReferenceError(field);
  }
}

/** Throws MalformedReferenceError naming the first bad field. */
export function validate(c: Correlation): void {
  if (!c.correlationid) {
    throw new MalformedReferenceError("correlationid", "missing reference");
  }
  check("correlationid", c.correlationid);
  if (c.causationid) check("causationid", c.causationid);
  if (c.sessionid) check("sessionid", c.sessionid);
}

/** Reads the three correlation attributes, ignoring any other keys, and
 * validates them. Empty optional attributes are dropped. */
export function fromAttributes(attrs: Readonly<Record<string, string>>): Correlation {
  const c: Correlation = { correlationid: attrs.correlationid ?? "" };
  if (attrs.causationid) c.causationid = attrs.causationid;
  if (attrs.sessionid) c.sessionid = attrs.sessionid;
  validate(c);
  return c;
}

/** The CloudEvents extension attributes (and JSON object) for c, omitting
 * empty optional fields and anything else. */
export function toAttributes(c: Correlation): Record<string, string> {
  const attrs: Record<string, string> = { correlationid: c.correlationid };
  if (c.causationid) attrs.causationid = c.causationid;
  if (c.sessionid) attrs.sessionid = c.sessionid;
  return attrs;
}

/** Returns a new "work:<uuid>" reference with a random lowercase UUIDv4.
 * Call it once when a new objective starts. */
export function newWorkRef(): string {
  try {
    return `work:${globalThis.crypto.randomUUID()}`;
  } catch (cause) {
    throw new WorkRefGenerationError({ cause });
  }
}

/** Returns root unchanged when it is a valid reference; mints a new work
 * reference when root is undefined, null or empty (a deliberately new
 * objective). A malformed root throws MalformedReferenceError and mints
 * nothing. */
export function inheritOrNew(root?: string | null): string {
  if (!root) return newWorkRef();
  check("correlationid", root);
  return root;
}
