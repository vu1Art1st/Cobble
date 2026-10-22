package platform

import "fmt"

// ValidateObjectID checks that id is a 24-character lowercase-hex MongoDB
// ObjectId, as required for pid/tid parameters.
func ValidateObjectID(id string) error {
	if len(id) != 24 {
		return fmt.Errorf("%w: %q: want 24 hex chars, got %d", ErrInvalidObjectID, id, len(id))
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return fmt.Errorf("%w: %q: char at %d is not lowercase hex", ErrInvalidObjectID, id, i)
		}
	}
	return nil
}
