package protocol

import (
	"crypto/rand"
	"fmt"
)

// NewWorkRef returns a new "work:<uuid>" reference, where uuid is a random
// lowercase RFC 4122 version 4 UUID. Call it once when a new shared objective
// starts and carry the result as CorrelationID on every record in its chain;
// references minted by other systems ("mail:thread/42") stay as they are.
func NewWorkRef() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("protocol: new work reference: %w", err)
	}
	b[6] = b[6]&0x0f | 0x40 // version 4
	b[8] = b[8]&0x3f | 0x80 // RFC 4122 variant
	return fmt.Sprintf("work:%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// InheritOrNewWorkRef returns root unchanged when it is a valid reference and
// mints a new one with NewWorkRef when root is empty. Pass an empty root only
// for a deliberately new objective. A malformed root returns ValidateRef's
// error and mints nothing, so a bad reference never turns into a second root.
func InheritOrNewWorkRef(root string) (string, error) {
	if root == "" {
		return NewWorkRef()
	}
	if err := ValidateRef(root); err != nil {
		return "", err
	}
	return root, nil
}
