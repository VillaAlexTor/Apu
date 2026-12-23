package device

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
	"github.com/jackc/pgx/v5"
)

type Proposal struct {
	Revision  int64      `json:"revision"`
	Code      string     `json:"code,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

// Match the nine symbols interpreted by Android. Do not accept arbitrary
// letters or allow the proposal inbox to carry text, labels or package IDs.
func validTimingCode(code string) bool {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	if len(code) != 11 || code[3] != '-' || code[7] != '-' {
		return false
	}
	var payload int64
	check := 0
	for i := 0; i < 10; i++ {
		if i == 3 || i == 7 {
			continue
		}
		n := strings.IndexByte(alphabet, code[i])
		if n < 0 {
			return false
		}
		payload = payload*32 + int64(n)
		check = (3*check + n) % 32
	}
	if alphabet[check] != code[10] || payload < 1<<39 {
		return false
	}
	payload -= 1 << 39
	end := payload % 1441
	start := payload / 1441 % 1441
	minutes := payload / 1441 / 1441 % 1441
	days := payload / 1441 / 1441 / 1441
	return days >= 1 && days <= 127 && ((end == 0 && start == 0 && minutes > 0) || (start > 0 && end > 0 && start != end))
}

func proposalAAD(a family.Actor, familyID, id string, revision int64) []byte {
	return []byte(fmt.Sprintf("apu-time-v1\n%s\n%s\n%s\n%d\n%s\n%s", a.TenantID, familyID, id, revision, a.UserID, a.Role))
}

func (r *Reports) pending(ctx context.Context, tx pgx.Tx, tenant, familyID, id string, rev int64) (Proposal, error) {
	proposal := Proposal{Revision: rev}
	var sealed []byte
	var sent, expires time.Time
	issuer := family.Actor{TenantID: tenant}
	err := tx.QueryRow(ctx, `SELECT issuer_id::text,issuer_role,created_at,expires_at,ciphertext
        FROM limit_proposals WHERE device_id=$1 AND expires_at>clock_timestamp()`, id).Scan(&issuer.UserID, &issuer.Role, &sent, &expires, &sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return proposal, nil
	}
	if err != nil {
		return Proposal{}, err
	}
	if _, err := authorize(ctx, tx, issuer, familyID, &sent); err != nil {
		if errors.Is(err, family.ErrNotFound) || errors.Is(err, family.ErrForbidden) {
			return proposal, nil
		}
		return Proposal{}, err
	}
	raw, err := r.vault.Open(nil, nil, sealed, proposalAAD(issuer, familyID, id, rev))
	if err != nil || !validTimingCode(string(raw)) {
		return Proposal{}, errors.New("invalid stored timing proposal")
	}
	utc := expires.UTC()
	proposal.Code, proposal.ExpiresAt = string(raw), &utc
	return proposal, nil
}

// A nil change reads. Empty code withdraws the exact pending version. Every
// successful write advances the revision, even when the code is later reused.
func (r *Reports) PanelProposal(ctx context.Context, a family.Actor, familyID, id string, change *Proposal) (Proposal, error) {
	if change != nil && (change.Revision < 1 || (change.Code != "" && !validTimingCode(change.Code))) {
		return Proposal{}, ErrUsage
	}
	var result Proposal
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := authorize(ctx, tx, a, familyID, nil); err != nil {
			return err
		}
		op := subscription.Read
		if change != nil {
			op = subscription.Write
		}
		if change == nil || change.Code != "" {
			if err := subscription.Require(ctx, tx, a.TenantID, op); err != nil {
				return err
			}
		}
		var rev int64
		err := tx.QueryRow(ctx, `SELECT limit_revision FROM devices WHERE tenant_id=$1 AND family_id=$2 AND id=$3 AND revoked_at IS NULL FOR UPDATE`, a.TenantID, familyID, id).Scan(&rev)
		if errors.Is(err, pgx.ErrNoRows) {
			return family.ErrNotFound
		}
		if err != nil {
			return err
		}
		if change == nil {
			result, err = r.pending(ctx, tx, a.TenantID, familyID, id, rev)
			if err != nil {
				return err
			}
			return audit(ctx, tx, a, "usage", "usage.proposal_read", id)
		}
		if change.Revision != rev {
			return ErrConflict
		}
		rev++
		result.Revision = rev
		action := "usage.proposal_withdrawn"
		if change.Code == "" {
			tag, err := tx.Exec(ctx, "DELETE FROM limit_proposals WHERE device_id=$1", id)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrConflict
			}
		} else {
			action = "usage.proposed"
			if r.vault.NonceSize() != 0 {
				return errors.New("unexpected proposal cipher mode")
			}
			sealed := r.vault.Seal(nil, nil, []byte(change.Code), proposalAAD(a, familyID, id, rev)) // #nosec G407 -- NewGCMWithRandomNonce
			var expires time.Time
			err = tx.QueryRow(ctx, `INSERT INTO limit_proposals(device_id,issuer_id,issuer_role,ciphertext)
                VALUES($1,$2,$3,$4) ON CONFLICT(device_id) DO UPDATE SET issuer_id=EXCLUDED.issuer_id,
                issuer_role=EXCLUDED.issuer_role,created_at=EXCLUDED.created_at,expires_at=EXCLUDED.expires_at,
                ciphertext=EXCLUDED.ciphertext RETURNING expires_at`, id, a.UserID, a.Role, sealed).Scan(&expires)
			if err != nil {
				return err
			}
			utc := expires.UTC()
			result.Code, result.ExpiresAt = change.Code, &utc
		}
		if _, err := tx.Exec(ctx, "UPDATE devices SET limit_revision=$2 WHERE id=$1", id, rev); err != nil {
			return err
		}
		return audit(ctx, tx, a, "usage", action, id)
	})
	if err != nil {
		return Proposal{}, err
	}
	return result, nil
}

func (r *Reports) ReviewProposal(ctx context.Context, id string, proof Proof) (Proposal, error) {
	var result Proposal
	err := r.signedUsage(ctx, id, "proposal", proof, func(tx pgx.Tx, a family.Actor, familyID string, _ int64) error {
		if err := subscription.Require(ctx, tx, a.TenantID, subscription.Read); err != nil {
			return err
		}
		var rev int64
		if err := tx.QueryRow(ctx, "SELECT limit_revision FROM devices WHERE id=$1", id).Scan(&rev); err != nil {
			return err
		}
		var err error
		result, err = r.pending(ctx, tx, a.TenantID, familyID, id, rev)
		if err != nil {
			return err
		}
		return audit(ctx, tx, a, "usage", "usage.proposal_reviewed", id)
	})
	if err != nil {
		return Proposal{}, err
	}
	return result, nil
}
