"""Read what agents may do from the registry's ops/review-policy.yaml.

The same reader as the Go package `policy`; both pass policy/testdata/cases.json.
A file that is missing or invalid means "ask", never "allowed". Needs PyYAML.
"""

import re
from pathlib import Path

import yaml

TIERS = ["ask", "act_notify", "silent"]
FILE = "ops/review-policy.yaml"

REGISTRY = "madelinecameron/registry"

# The standing permissions of 2026-12-23 let agents handle keys for the
# company's own services, create a machine and adopt a repo, so those do not
# match. A key of a customer, a bank, Stripe or the owner still does.
_KEYWORDS = re.compile(
    r"(?i)\b("
    r"billing|invoice|payment|budget|paid (account|plan)|provision\w*"
    r"|customers?|bank\w*|stripe|personal accounts?|oauth|consent screens?|sign-?in screens?"
    r"|drop (the )?(database|table|role)|delete (the )?backups?|destructive migration"
    r"|feature flag|rollout|tailnet polic\w+|tailnet-policy|restart\w* vault"
    r"|DELEGATION\.md|review-policy\.yaml"
    r"|send (an )?email"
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


def _limit_refusal(name, target, proof):
    """Why the proof does not meet the limit of the five actions, or ""."""
    owner = REGISTRY.split("/")[0]
    if name in ("adopt-repo", "create-private-repo") and not target.startswith(owner + "/"):
        return f"{target} is not a repo the company owns"
    if name == "create-private-repo" and "ticket" not in proof and "signed" not in proof:
        return "a private repo needs an approved ticket or a change signed by an owner machine"
    if name == "drop-database" and not ("ticket" in proof and "backup" in proof):
        return "a database is dropped only when an approved ticket names it, after a checked backup"
    if name == "issue-service-key" and "own-service" not in proof:
        return f"{target} is not shown to be a key of the company's own services"
    if name == "issue-service-key" and target == "litellm" and "cap" not in proof:
        return "a LiteLLM key needs a monthly cap"
    if name == "create-machine" and "costs-money" in proof and "spending" not in proof:
        return "a machine that costs money needs the spending permission"
    return ""


class Policy:
    def __init__(self, registry):
        """Read <registry>/ops/review-policy.yaml. `err` is why it could not be read, or None."""
        self.err = None
        self._repos = {}
        self._actions = {}
        self._protected = []
        try:
            doc = yaml.safe_load((Path(registry) / FILE).read_text())
            actions = doc["actions"]
            if not isinstance(actions, dict) or not all(isinstance(a, dict) for a in actions.values()):
                raise ValueError("no actions mapping")
            if not isinstance(doc.get("repos"), dict):
                raise ValueError("no repos mapping")
            self._repos = {r: (v or {}).get("stage") or "live" for r, v in doc["repos"].items()}
            self._actions = actions
            self._protected = doc.get("protected") or []
        except (OSError, yaml.YAMLError, TypeError, KeyError, ValueError) as e:
            self.err = e

    def stage(self, repo):
        """Default unlisted repositories to internal only after a successful load."""
        if self.err:
            return "live"
        return next((stage for name, stage in self._repos.items() if name.casefold() == repo.casefold()), "internal")

    def repos(self):
        """The repos in the file's `repos:`, sorted."""
        return sorted(self._repos)

    def hard_stops(self):
        """[{"name", "text"}] in file order."""
        return [{"name": n, "text": a["hard_stop"]} for n, a in self._actions.items() if a.get("hard_stop")]

    def protected(self, repo):
        """The `protected:` patterns for the repo's files, in file order: a change to a
        matching file waits for the owner. Patterns are fnmatch.fnmatchcase globs. An
        unqualified entry names a file of the registry, owner/repo:pattern one of another
        repo; an entry narrowed to a key with `#` is left out."""
        out = []
        for e in self._protected:
            if "#" in e:
                continue
            r, sep, pattern = e.partition(":")
            if not sep:
                r, pattern = REGISTRY, e
            if r.lower() == repo.lower():
                out.append(pattern)
        return out

    def may(self, name, target, proof=()):
        """Whether an agent may take the action on the target.

        The target is a repo (owner/repo), a repo and path (owner/repo:path) or a
        machine name. The limits the file only describes in words are returned
        for the caller to check. `proof` is what the caller has shown: "ticket",
        "signed", "backup", "cap", "own-service", "costs-money", "spending". The five actions
        adopt-repo, create-private-repo, drop-database, issue-service-key and
        create-machine are refused when it does not meet their limit.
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
        why = _limit_refusal(name, target, proof)
        if why:
            return _decision(limits=limits, reason=why)
        does = a.get("does")
        d = _decision(True, a["ceiling"], limits, (does + " is allowed") if does else name + " is allowed")
        # adopt-repo and drop-database have no limit left that _limit_refusal did not check.
        if name in ("adopt-repo", "drop-database"):
            d["check_limits"] = False
        return d
