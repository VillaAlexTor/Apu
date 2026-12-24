package httpapi

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/identity"
)

func testDigest(value string) []byte {
	hash := sha256.Sum256([]byte(value))
	return hash[:]
}

func TestAtomicMFAPostgres(t *testing.T) {
	pool := familyTestDatabase(t)
	ctx := t.Context()
	users := identity.NewStore(pool)
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users(email,display_name,password_hash,platform_role)
        VALUES ('operator@example.invalid','Operator','synthetic','platform_admin')`)
	find := func() identity.User {
		t.Helper()
		user, err := users.FindUserByEmail(ctx, "operator@example.invalid")
		if err != nil {
			t.Fatal(err)
		}
		return user
	}
	expiry := time.Now().Add(time.Hour)
	challenge := func(purpose, token string) identity.AuthChallenge {
		t.Helper()
		if err := users.CreateAuthChallenge(ctx, find(), purpose, testDigest(token), expiry); err != nil {
			t.Fatal(err)
		}
		c, err := users.AuthChallengeByToken(ctx, token, purpose)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	login := func(proof identity.MFAProof, token string) error {
		_, err := users.CreateMFASession(ctx, proof, testDigest(token), testDigest("csrf"), expiry)
		return err
	}
	enroll := challenge("mfa_enroll", "first")
	encrypted, err := users.SetAuthChallengeSecret(ctx, enroll.ID, []byte("first-ciphertext"))
	if err != nil {
		t.Fatal(err)
	}
	again, err := users.SetAuthChallengeSecret(ctx, enroll.ID, []byte("other-tab-ciphertext"))
	if err != nil || string(again) != string(encrypted) {
		t.Fatal("two tabs generated different enrollment secrets", err)
	}
	enroll.PendingSecretEncrypted = encrypted
	rc := testDigest("one-time-recovery")
	setup := identity.MFAProof{Challenge: enroll, Step: 10, RecoveryHashes: [][]byte{rc}}
	exec(`ALTER TABLE audit_log ADD CONSTRAINT fail_login CHECK (action<>'auth.login.succeeded') NOT VALID`)
	if err := login(setup, "before"); err == nil || find().MFAEnabled {
		t.Fatal("partial enrollment survived audit failure")
	}
	exec("ALTER TABLE audit_log DROP CONSTRAINT fail_login")
	if err := login(setup, "first-session"); err != nil || !find().MFAEnabled {
		t.Fatal("enrollment retry failed", err)
	}
	if err := login(setup, "replay"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatal("enrollment replay", err)
	}
	verify := identity.MFAProof{Challenge: challenge("mfa_verify", "second"), Step: 10}
	if err := login(verify, "reused-step"); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("step reused", err)
	}
	verify.Step++
	var group sync.WaitGroup
	results := make(chan error, 4)
	for i := range cap(results) {
		group.Go(func() { results <- login(verify, fmt.Sprintf("login-%d", i)) })
	}
	group.Wait()
	close(results)
	accepted := 0
	for err := range results {
		if err == nil {
			accepted++
		} else if !errors.Is(err, identity.ErrNotFound) {
			t.Fatal(err)
		}
	}
	if accepted != 1 {
		t.Fatalf("issued %d sessions for one challenge", accepted)
	}

	recovery := identity.MFAProof{Challenge: challenge("mfa_verify", "third"), RecoveryHash: rc}
	if err := login(recovery, "first-session"); err == nil {
		t.Fatal("duplicate session token accepted")
	}
	if err := login(recovery, "recovered"); err != nil {
		t.Fatal("failed transaction consumed recovery code", err)
	}
	recovery.Challenge = challenge("mfa_verify", "fourth")
	if err := login(recovery, "reused-recovery"); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("recovery code reused", err)
	}
	for range 8 {
		if err := users.RecordAuthChallengeFailure(ctx, recovery.Challenge.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := login(identity.MFAProof{Challenge: recovery.Challenge, Step: 12}, "locked"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("locked challenge: %v", err)
	}
}

func TestLoginRevocationPostgres(t *testing.T) {
	pool := familyTestDatabase(t)
	ctx := t.Context()
	users := identity.NewStore(pool)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	operator := identity.User{ID: testUserID}
	_, err := pool.Exec(ctx, `INSERT INTO users(id,email,display_name,password_hash,platform_role)
        VALUES($1,'op@example.invalid','Operator','test','platform_admin'),($2,'u@example.invalid','Member','old',NULL)`,
		operator.ID, testFamilyID)
	must(err)
	tenant, err := users.CreateTenant(ctx, operator, "Tenant", "tenant")
	must(err)
	_, err = pool.Exec(ctx, "INSERT INTO tenant_users(tenant_id,user_id,role) VALUES($1,$2,'tenant_admin')", tenant.ID, testFamilyID)
	must(err)
	expires := time.Now().Add(time.Hour)
	for _, action := range []string{"password", "role", "revoke", "suspend", "reset"} {
		t.Run(action, func(t *testing.T) {
			ctx := t.Context()
			user, err := users.FindUserByEmail(ctx, "u@example.invalid")
			if err != nil {
				t.Fatal(err)
			}
			seedSession(t, pool, user.ID, action, true)
			if err := users.CreateAuthChallenge(ctx, user, "mfa_enroll", testDigest(action+"-otp"), expires); err != nil {
				t.Fatal(err)
			}
			if err := users.CreatePasswordReset(ctx, user, testDigest(action+"-reset"), expires); err != nil {
				t.Fatal(err)
			}
			switch action {
			case "password":
				err = users.ChangePassword(ctx, user, "changed")
			case "role":
				err = users.SetMembershipRole(ctx, operator, tenant.ID, user.ID, "tenant_admin")
				if err != nil {
					t.Fatal(err)
				}
				if _, err = users.SessionByToken(ctx, action); err != nil {
					t.Fatal("unchanged role revoked session", err)
				}
				err = users.SetMembershipRole(ctx, operator, tenant.ID, user.ID, "guardian")
			case "revoke":
				var count int64
				count, err = users.RevokeUserSessions(ctx, operator, user.ID)
				if count != 1 {
					t.Fatalf("revoked %d sessions, %v", count, err)
				}
			case "suspend":
				if err = users.SetUserStatus(ctx, operator, user.ID, "suspended"); err != nil {
					t.Fatal(err)
				}
				err = users.SetUserStatus(ctx, operator, user.ID, "active")
			case "reset":
				_, err = users.ResetPassword(ctx, action+"-reset", "reset")
			}
			if err != nil {
				t.Fatal(err)
			}
			denied := func(err error) {
				t.Helper()
				if !errors.Is(err, identity.ErrNotFound) {
					t.Fatalf("old credential accepted or wrong error: %v", err)
				}
			}
			_, err = users.SessionByToken(ctx, action)
			denied(err)
			_, err = users.AuthChallengeByToken(ctx, action+"-otp", "mfa_enroll")
			denied(err)
			_, resetErr := users.ResetPassword(ctx, action+"-reset", "stale")
			denied(resetErr)
			denied(users.ChangePassword(ctx, user, "stale"))
			denied(users.CreateAuthChallenge(ctx, user, "mfa_enroll", testDigest("stale"), expires))
			_, err = users.CreateSession(ctx, user, testDigest("stale"), testDigest("csrf"), expires)
			denied(err)
		})
	}
}
