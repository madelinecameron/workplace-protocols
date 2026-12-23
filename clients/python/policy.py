"""Read what agents may do from the registry's ops/review-policy.yaml.

The same reader as the Go package `policy`; both pass policy/testdata/cases.json.
A file that is missing or invalid means "ask", never "allowed". Needs PyYAML.
"""

import re
from pathlib import Path

import yaml

TIERS = ["ask", "act_notify", "silent"]
FILE = "ops/review-policy.yaml"

_KEYWORDS = re.compile(
    r"(?i)\b("
    r"billing|invoice|payment|budget|paid (account|plan)|provision\w*"
    r"|credentials?|secrets?|api keys?|rotat\w+ (the |a )?(key|token|secret)|revok\w+|oauth"
    r"|drop (the )?(database|table|role)|delete (the )?backups?|destructive migration"
    r"|feature flag|rollout|tailnet polic\w+|tailnet-policy|restart vault"
    r"|DELEGATION\.md|review-policy\.yaml"
    r"|send (an )?email|customers?"
    r")\b"
)


def find_hard_stop(text):
    """The first hard-stop phrase in an issue's title and body, or ""."""
    m = _KEYWORDS.search(text)
    return m.group(0) if m else ""


def _decision(allowed=False, tier="ask", limits="", reason="", hard_stop=""):
    # check_limits: allowed, and the limits are words the reader did not check.
    # "allowed" with "check_limits" is not a yes: the caller must prove the limits are met, or ask.
    return {
        "allowed": allowed,
        "tier": tier,
        "limits": limits,
        "check_limits": bool(allowed and limits),
        "reason": reason,
        "hard_stop": hard_stop,
    }


class Policy:
    def __init__(self, registry):
        """Read <registry>/ops/review-policy.yaml. `err` is why it could not be read, or None."""
        self.err = None
        self._repos = {}
        self._actions = {}
        try:
            doc = yaml.safe_load((Path(registry) / FILE).read_text())
            actions = doc["actions"]
            if not isinstance(actions, dict) or not all(isinstance(a, dict) for a in actions.values()):
                raise ValueError("no actions mapping")
            self._repos = {r: (v or {}).get("stage") or "live" for r, v in (doc.get("repos") or {}).items()}
            self._actions = actions
        except (OSError, yaml.YAMLError, TypeError, KeyError, ValueError) as e:
            self.err = e

    def stage(self, repo):
        """The repo's stage. A repo that is not listed, or a file that cannot be read, gives "live"."""
        return self._repos.get(repo, "live")

    def hard_stops(self):
        """[{"name", "text"}] in file order."""
        return [{"name": n, "text": a["hard_stop"]} for n, a in self._actions.items() if a.get("hard_stop")]

    def may(self, name, target):
        """Whether an agent may take the action on the target.

        The target is a repo (owner/repo), a repo and path (owner/repo:path) or a
        machine name. The limits the file only describes in words are returned
        for the caller to check.
        """
        if self.err:
            return _decision(reason=FILE + " is missing or invalid")
        a = self._actions.get(name)
        if a is None:
            return _decision(reason="the policy has no action " + name)
        if a.get("hard_stop"):
            return _decision(reason=name + " is a hard stop: ask the owner", hard_stop=name)
        limits = a.get("limits") or ""
        if target in (a.get("except") or []):
            stop = next((s["name"] for s in self.hard_stops() if target.lower() in s["text"].lower()), "")
            return _decision(limits=limits, reason=f"{name} never acts on {target}", hard_stop=stop)
        repo, _, path = target.partition(":")
        scope = a.get("scope") or {}
        repos = scope.get("repositories")
        if repos is not None:
            if repo not in repos:
                return _decision(limits=limits, reason=f"{repo} is not listed for {name}")
            paths = (repos[repo] or {}).get("paths") or []
            if paths and path not in paths:
                return _decision(limits=limits, reason=f'{name} may not touch "{path}" in {repo}')
        want = scope.get("stage")
        if want and self.stage(repo) != want:
            return _decision(limits=limits, reason=f"{repo} is at stage {self.stage(repo)}, not {want}")
        guard = a.get("guard")
        if guard and not guard.get("live"):
            return _decision(limits=limits, reason="its guard is not live: " + guard.get("what", ""))
        does = a.get("does")
        return _decision(
            True, a["ceiling"], limits, (does + " is allowed") if does else name + " is allowed"
        )
