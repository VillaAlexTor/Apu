package identity

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Authentication, revocation and password changes all lock the account before
// touching a challenge, reset link or session. A request that already verified
// an old password cannot mint a session after revocation commits.
func lockLogin(ctx context.Context, tx pgx.Tx, user User) error {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT true FROM users WHERE id=$1 AND status='active'
        AND auth_version=$2 AND (mfa_enabled_at IS NOT NULL)=$3 FOR UPDATE`,
		user.ID, user.AuthVersion, user.MFAEnabled).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func invalidateLogin(ctx context.Context, tx pgx.Tx, userID string) (int64, error) {
	tag, err := tx.Exec(ctx, `UPDATE users SET auth_version=auth_version+1 WHERE id=$1`, userID)
	if err != nil {
		return 0, fmt.Errorf("rotate login version: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return 0, ErrNotFound
	}
	if _, err := tx.Exec(ctx, `UPDATE auth_challenges SET consumed_at=now(),pending_secret_encrypted=NULL
        WHERE user_id=$1 AND consumed_at IS NULL`, userID); err != nil {
		return 0, fmt.Errorf("invalidate challenges: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE password_reset_tokens SET used_at=now()
        WHERE user_id=$1 AND used_at IS NULL`, userID); err != nil {
		return 0, fmt.Errorf("invalidate resets: %w", err)
	}
	tag, err = tx.Exec(ctx, `UPDATE sessions SET revoked_at=now()
        WHERE user_id=$1 AND revoked_at IS NULL`, userID)
	if err != nil {
		return 0, fmt.Errorf("revoke login sessions: %w", err)
	}
	return tag.RowsAffected(), nil
}

func invalidateAccess(ctx context.Context, tx pgx.Tx, userID string) (int64, error) {
	count, err := invalidateLogin(ctx, tx, userID)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM pairing_codes WHERE issuer_id=$1`, userID); err != nil {
		return 0, fmt.Errorf("invalidate user pairing codes: %w", err)
	}
	return count, nil
}

func finishMFA(ctx context.Context, tx pgx.Tx, proof MFAProof) error {
	c := proof.Challenge
	tag, err := tx.Exec(ctx, `UPDATE auth_challenges SET consumed_at=clock_timestamp(),pending_secret_encrypted=NULL
        WHERE id=$1 AND user_id=$2 AND purpose=$3 AND consumed_at IS NULL
          AND expires_at>clock_timestamp() AND attempt_count<8
          AND pending_secret_encrypted IS NOT DISTINCT FROM $4::bytea`, c.ID, c.User.ID, c.Purpose, c.PendingSecretEncrypted)
	if err != nil {
		return fmt.Errorf("consume MFA challenge: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	switch c.Purpose {
	case "mfa_enroll":
		if c.User.MFAEnabled || len(c.PendingSecretEncrypted) == 0 || len(proof.RecoveryHashes) == 0 {
			return ErrNotFound
		}
		return enableMFA(ctx, tx, c.User.ID, c.PendingSecretEncrypted, proof.Step, proof.RecoveryHashes)
	case "mfa_verify":
		if !c.User.MFAEnabled {
			return ErrNotFound
		}
		if len(proof.RecoveryHash) > 0 {
			return consumeRecoveryCode(ctx, tx, c.User.ID, proof.RecoveryHash)
		}
		return consumeTOTP(ctx, tx, c.User.ID, proof.Step)
	default:
		return ErrNotFound
	}
}
