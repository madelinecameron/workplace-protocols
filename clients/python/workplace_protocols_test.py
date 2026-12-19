"""Run with: python3 -m unittest discover -s clients/python -p '*_test.py'"""

import contextlib
import io
import json
import re
import sys
import unittest
import uuid
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent))

import workplace_protocols as wp  # noqa: E402

FIXTURE = Path(__file__).resolve().parents[2] / "protocol" / "testdata" / "correlation_cases.json"
WORK_REF = re.compile(r"work:[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}")


def load_cases():
    doc = json.loads(FIXTURE.read_text(encoding="utf-8"))
    assert doc["version"] == wp.VERSION, doc["version"]
    return doc["cases"]


class FixtureTest(unittest.TestCase):
    def test_cases(self):
        cases = load_cases()
        self.assertEqual(len(cases), 26)
        for tc in cases:
            with self.subTest(tc["name"]):
                if tc["valid"]:
                    c = wp.from_attributes(tc["input"])
                    self.assertEqual(c.attributes(), tc["input"])
                    self.assertEqual(json.loads(json.dumps(c.attributes())), tc["input"])
                    self.assertEqual(wp.from_attributes(c.attributes()), c)
                else:
                    with self.assertRaises(wp.MalformedReferenceError) as cm:
                        wp.from_attributes(tc["input"])
                    self.assertEqual(cm.exception.field, tc["field"])

    def test_inherit_never_mints_for_a_malformed_root(self):
        for tc in load_cases():
            root = tc["input"].get("correlationid", "")
            if not root:
                continue
            with self.subTest(tc["name"]):
                if tc.get("field") == "correlationid":
                    with mock.patch.object(wp, "new_work_ref") as mint:
                        with self.assertRaises(wp.MalformedReferenceError):
                            wp.inherit_or_new(root)
                    mint.assert_not_called()
                else:
                    self.assertIs(wp.inherit_or_new(root), root)


class ReferenceTest(unittest.TestCase):
    def test_multibyte_byte_limit(self):
        wp.validate_ref("work:" + "é" * 125)  # 255 bytes, 130 characters
        for ref in ("work:" + "é" * 125 + "a", "work:" + "€" * 84):  # 256 and 257 bytes
            with self.assertRaises(wp.MalformedReferenceError):
                wp.validate_ref(ref)
        with self.assertRaises(wp.MalformedReferenceError) as cm:
            wp.from_attributes({"correlationid": "mail:thread/42", "sessionid": "s:" + "ü" * 127})
        self.assertEqual(cm.exception.field, "sessionid")

    def test_trailing_newline_in_namespace(self):
        with self.assertRaises(wp.MalformedReferenceError):
            wp.validate_ref("mail\n:thread/42")

    def test_unrelated_keys_are_dropped(self):
        c = wp.from_attributes({
            "correlationid": "mail:thread/42",
            "causationid": "mail:message/7",
            "traceparent": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01",
            "type": "mail.message.sent",
        })
        self.assertEqual(c.attributes(), {"correlationid": "mail:thread/42", "causationid": "mail:message/7"})

    def test_missing_fields(self):
        with self.assertRaises(wp.MalformedReferenceError) as cm:
            wp.from_attributes({})
        self.assertEqual(cm.exception.field, "correlationid")
        c = wp.from_attributes({"correlationid": "operator:482", "causationid": "", "sessionid": ""})
        self.assertEqual(c.attributes(), {"correlationid": "operator:482"})

    def test_errors_do_not_echo_input(self):
        with self.assertRaises(wp.MalformedReferenceError) as cm:
            wp.from_attributes({"correlationid": "secret-ish value"})
        self.assertNotIn("secret-ish", str(cm.exception))


class WorkRefTest(unittest.TestCase):
    def test_new_roots_are_distinct_uuid4(self):
        a, b = wp.inherit_or_new(None), wp.inherit_or_new("")
        self.assertNotEqual(a, b)
        for ref in (a, b, wp.new_work_ref()):
            self.assertRegex(ref, WORK_REF)
            u = uuid.UUID(ref.removeprefix("work:"))
            self.assertEqual(u.version, 4)
            self.assertEqual(u.variant, uuid.RFC_4122)
            wp.validate_ref(ref)

    def test_replays_operator_and_mail_roots(self):
        for root in ("operator:482", "operator:root/run-0001", "mail:thread/42", "mail.archive:thread/42"):
            self.assertEqual(wp.inherit_or_new(root), root)

    def test_generation_error_is_distinct(self):
        with mock.patch.object(wp.uuid, "uuid4", side_effect=OSError("no entropy")):
            with self.assertRaises(wp.WorkRefGenerationError):
                wp.new_work_ref()
            self.assertEqual(wp.inherit_or_new("mail:thread/42"), "mail:thread/42")
        self.assertFalse(issubclass(wp.WorkRefGenerationError, wp.MalformedReferenceError))


class MainTest(unittest.TestCase):
    def run_main(self, *argv):
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = wp.main(list(argv))
        return code, out.getvalue(), err.getvalue()

    def test_new(self):
        code, out, err = self.run_main("new")
        self.assertEqual((code, err), (0, ""))
        self.assertRegex(out, WORK_REF.pattern + "\n$")

    def test_check(self):
        self.assertEqual(self.run_main("check", "operator:482"), (0, "operator:482\n", ""))
        code, out, err = self.run_main("check", "Bad Ref")
        self.assertEqual((code, out), (1, ""))
        self.assertNotIn("Bad Ref", err)

    def test_usage(self):
        code, out, err = self.run_main("check")
        self.assertEqual((code, out), (2, ""))
        code, _, err = self.run_main("check", "a:b", "extra-arg")
        self.assertEqual(code, 2)
        self.assertNotIn("extra-arg", err)


if __name__ == "__main__":
    unittest.main()
