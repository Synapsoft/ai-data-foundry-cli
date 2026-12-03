package ops

import (
	"fmt"
	"regexp"
	"strings"
)

// safeIDPattern is an identifier format safe in URL path segments (letters, digits, `.`, `_`, `-`).
// It excludes path separators and URL reserved characters (`?`, `#`, `%`, spaces, ...).
var safeIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// ValidateID validates identifiers interpolated into URL paths (project_id, document_uuid)
// to prevent path escape and URL tampering. Characters outside the whitelist and `..` are rejected.
func ValidateID(kind, v string) error {
	if v == "" {
		return fmt.Errorf("%s is required", kind)
	}
	if !safeIDPattern.MatchString(v) || v == "." || strings.Contains(v, "..") {
		return fmt.Errorf("invalid %s format: %q", kind, v)
	}
	return nil
}

// ValidateDocumentUUID checks that document_uuid is an RFC-4122 UUID. It is the one check for every uuid
// that names a local path (output_dir/<uuid>/, <dest>/<uuid>.zip), whether it came from the user, the model
// or the server: names that are safe in a URL but special on disk (".", ".git") would make result retrieval
// delete and recreate the wrong directory. It uses the same pattern as IsResultDirName.
func ValidateDocumentUUID(uuid string) error {
	if uuid == "" {
		return fmt.Errorf("document_uuid is required")
	}
	if !IsResultDirName(uuid) {
		return fmt.Errorf("invalid document_uuid format (want a UUID such as 550e8400-e29b-41d4-a716-446655440000): %q", uuid)
	}
	return nil
}
