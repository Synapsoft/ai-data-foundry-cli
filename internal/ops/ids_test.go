package ops

import "testing"

// document_uuid becomes a directory name (output_dir/<uuid>/) that is deleted and recreated, so only real
// UUIDs may pass. Names that are safe in a URL but special on disk (".", ".git") must be rejected too.
func TestValidateDocumentUUIDAcceptsOnlyUUIDs(t *testing.T) {
	for _, bad := range []string{"", ".", "..", ".git", "docs", "uuid-42", uuidA + "x", "../" + uuidA, uuidA + "/..", " " + uuidA} {
		if err := ValidateDocumentUUID(bad); err == nil {
			t.Errorf("ValidateDocumentUUID(%q) must fail", bad)
		}
	}
	for _, good := range []string{uuidA, uuidB, "550E8400-E29B-41D4-A716-446655440000"} {
		if err := ValidateDocumentUUID(good); err != nil {
			t.Errorf("ValidateDocumentUUID(%q): %v", good, err)
		}
	}
}
