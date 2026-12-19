"""Correlation references for protocol v2, matching the Go package protocol.

Import it directly (put clients/python on sys.path) or run it as a script:

    python3 clients/python/workplace_protocols.py new        # mint work:<uuid>
    python3 clients/python/workplace_protocols.py check REF  # validate REF

Both print only the reference on success and exit 1 on invalid input.
"""

from __future__ import annotations

import re
import sys
import uuid
from dataclasses import dataclass
from typing import Mapping, Optional

VERSION = "2"
MAX_REF_BYTES = 255

_NAMESPACE = re.compile(r"[a-z][a-z0-9_-]*(\.[a-z][a-z0-9_-]*)*")
_WHITESPACE = (" ", "\t", "\r", "\n")


class MalformedReferenceError(ValueError):
    """A supplied reference is not a valid namespaced reference.

    field names the correlation attribute that was rejected, or is None when
    validate_ref was called on a bare reference. The message never includes
    the rejected value.
    """

    def __init__(self, field: Optional[str] = None, reason: str = "malformed reference"):
        self.field = field
        super().__init__(f"{field}: {reason}" if field else reason)


class WorkRefGenerationError(RuntimeError):
    """The system could not generate a random UUID for a new work reference."""


def validate_ref(ref: str) -> None:
    """Raise MalformedReferenceError unless ref is "namespace:value" with a
    lower-case dotted namespace, a non-empty value without whitespace and at
    most 255 UTF-8 bytes in total."""
    namespace, sep, value = ref.partition(":")
    if (
        not sep
        or len(ref.encode("utf-8")) > MAX_REF_BYTES
        or not _NAMESPACE.fullmatch(namespace)
        or not value
        or any(c in value for c in _WHITESPACE)
    ):
        raise MalformedReferenceError()


def _check(field: str, ref: str) -> None:
    try:
        validate_ref(ref)
    except MalformedReferenceError:
        raise MalformedReferenceError(field) from None


@dataclass(frozen=True)
class Correlation:
    """correlationid is the fixed root of an objective; causationid and
    sessionid are optional, and an empty string means absent."""

    correlationid: str
    causationid: str = ""
    sessionid: str = ""

    def validate(self) -> None:
        if not self.correlationid:
            raise MalformedReferenceError("correlationid", "missing reference")
        _check("correlationid", self.correlationid)
        if self.causationid:
            _check("causationid", self.causationid)
        if self.sessionid:
            _check("sessionid", self.sessionid)

    def attributes(self) -> dict[str, str]:
        """The CloudEvents extension attributes (and JSON object), omitting
        empty optional fields."""
        attrs = {"correlationid": self.correlationid}
        if self.causationid:
            attrs["causationid"] = self.causationid
        if self.sessionid:
            attrs["sessionid"] = self.sessionid
        return attrs


def from_attributes(attrs: Mapping[str, str]) -> Correlation:
    """Read the three correlation attributes, ignoring any other keys, and
    validate them. Raises MalformedReferenceError naming the first bad field."""
    c = Correlation(
        correlationid=attrs.get("correlationid", ""),
        causationid=attrs.get("causationid", ""),
        sessionid=attrs.get("sessionid", ""),
    )
    c.validate()
    return c


def new_work_ref() -> str:
    """Return a new "work:<uuid>" reference with a random lowercase UUIDv4.
    Call it once when a new objective starts."""
    try:
        return f"work:{uuid.uuid4()}"
    except Exception as e:
        raise WorkRefGenerationError("cannot generate a work reference") from e


def inherit_or_new(root: Optional[str]) -> str:
    """Return root unchanged when it is a valid reference; mint a new work
    reference when root is None or empty (a deliberately new objective). A
    malformed root raises MalformedReferenceError and mints nothing."""
    if not root:
        return new_work_ref()
    _check("correlationid", root)
    return root


def main(argv: list[str]) -> int:
    if argv == ["new"]:
        try:
            print(new_work_ref())
        except WorkRefGenerationError as e:
            print(f"workplace_protocols: {e}", file=sys.stderr)
            return 1
        return 0
    if len(argv) == 2 and argv[0] == "check":
        try:
            validate_ref(argv[1])
        except MalformedReferenceError as e:
            print(f"workplace_protocols: {e}", file=sys.stderr)
            return 1
        print(argv[1])
        return 0
    print("usage: workplace_protocols.py new | check REF", file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
