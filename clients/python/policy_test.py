import json
import tempfile
import unittest
from pathlib import Path

import policy

TESTDATA = Path(__file__).resolve().parents[2] / "policy" / "testdata"
CASES = json.loads((TESTDATA / "cases.json").read_text())


class PolicyTest(unittest.TestCase):
    def test_may(self):
        for c in CASES["cases"]:
            with self.subTest(c["name"]):
                got = policy.Policy(TESTDATA / c["registry"]).may(c["action"], c["target"], c.get("proof", []))
                self.assertEqual(got, c["want"])

    def test_stage_and_hard_stops(self):
        p = policy.Policy(TESTDATA / "registry")
        self.assertEqual(p.stage("MadelineCameron/IffNot"), "live")
        for repo, want in CASES["stages"].items():
            self.assertEqual(p.stage(repo), want)
        self.assertEqual([s["name"] for s in p.hard_stops()], CASES["hard_stops"])
        self.assertTrue(all(s["text"] for s in p.hard_stops()))
        self.assertEqual(policy.TIERS, ["ask", "act_notify", "silent"])

    def test_find_hard_stop(self):
        for text, want in CASES["keywords"].items():
            self.assertEqual(policy.find_hard_stop(text), want)

    def test_stage_without_policy(self):
        self.assertEqual(policy.Policy(TESTDATA / "missing").stage("someone/unlisted"), "live")

    def test_missing_inventory(self):
        with tempfile.TemporaryDirectory() as root:
            file = Path(root) / policy.FILE
            file.parent.mkdir()
            file.write_text("actions: {}\n")
            reader = policy.Policy(root)
            self.assertIsNotNone(reader.err)
            self.assertEqual(reader.stage("someone/unlisted"), "live")

    def test_repos(self):
        repos = policy.Policy(TESTDATA / "registry").repos()
        for repo in CASES["stages"]:
            self.assertEqual(repo in repos, repo != "someone/unlisted")
        self.assertEqual(repos, sorted(repos))

    def test_protected(self):
        p = policy.Policy(TESTDATA / "registry")
        for repo, want in CASES["protected"].items():
            self.assertEqual(p.protected(repo), want)


if __name__ == "__main__":
    unittest.main()
