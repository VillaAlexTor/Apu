package identity

import "time"

type AuthChallenge struct {
	ID                     string
	Purpose                string
	User                   User
	PendingSecretEncrypted []byte
	MFASecretEncrypted     []byte
	AttemptCount           int
	ExpiresAt              time.Time
}

// MFAProof contains only the server-validated result of an MFA attempt.
// Plaintext enrollment secrets and recovery codes stay out of the store.
type MFAProof struct {
	Challenge      AuthChallenge
	Step           int64
	RecoveryHash   []byte
	RecoveryHashes [][]byte
}
