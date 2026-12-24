package identity

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound      = errors.New("identity not found")
	ErrEmailConflict = errors.New("email is already registered")
	ErrConflict      = errors.New("identity state conflict")
)

type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (store *Store) FindUserByEmail(ctx context.Context, email string) (User, error) {
	var user User
	err := store.pool.QueryRow(ctx, `
		SELECT id::text, email::text, display_name, COALESCE(password_hash, ''), status, platform_role,
		       (mfa_enabled_at IS NOT NULL), auth_version
		FROM users
		WHERE email = $1
	`, email).Scan(
		&user.ID,
		&user.Email,
		&user.DisplayName,
		&user.PasswordHash,
		&user.Status,
		&user.PlatformRole,
		&user.MFAEnabled,
		&user.AuthVersion,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("find user by email: %w", err)
	}
	return user, nil
}

func (store *Store) Memberships(ctx context.Context, userID string) ([]Membership, error) {
	rows, err := store.pool.Query(ctx, `
		SELECT tenant_id::text, tenants.name, tenant_users.role
		FROM tenant_users
		JOIN tenants ON tenants.id = tenant_users.tenant_id
		WHERE tenant_users.user_id = $1
		  AND tenant_users.status = 'active'
		  AND tenants.status = 'active'
		ORDER BY tenants.name
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("query memberships: %w", err)
	}
	defer rows.Close()

	memberships, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Membership])
	if err != nil {
		return nil, fmt.Errorf("collect memberships: %w", err)
	}
	return memberships, nil
}

func (store *Store) CreateSession(
	ctx context.Context,
	user User,
	tokenHash []byte,
	csrfHash []byte,
	expiresAt time.Time,
) (Session, error) {
	return store.createSession(ctx, user, tokenHash, csrfHash, expiresAt, nil)
}

func (store *Store) CreateMFASession(
	ctx context.Context,
	proof MFAProof,
	tokenHash []byte,
	csrfHash []byte,
	expiresAt time.Time,
) (Session, error) {
	return store.createSession(ctx, proof.Challenge.User, tokenHash, csrfHash, expiresAt, &proof)
}

func (store *Store) createSession(
	ctx context.Context,
	user User,
	tokenHash []byte,
	csrfHash []byte,
	expiresAt time.Time,
	proof *MFAProof,
) (Session, error) {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return Session{}, fmt.Errorf("begin session transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	if err := lockLogin(ctx, tx, user); err != nil {
		return Session{}, err
	}
	mfaVerified := proof != nil
	if mfaVerified {
		if err := finishMFA(ctx, tx, *proof); err != nil {
			return Session{}, err
		}
		user.MFAEnabled = true
	}

	var session Session
	session.User = user
	session.CSRFHash = csrfHash
	session.ExpiresAt = expiresAt
	session.MFAVerified = mfaVerified
	err = tx.QueryRow(ctx, `
		INSERT INTO sessions (user_id, token_hash, csrf_hash, expires_at, mfa_verified_at)
		VALUES ($1, $2, $3, $4, CASE WHEN $5 THEN now() ELSE NULL END)
		RETURNING id::text
	`, user.ID, tokenHash, csrfHash, expiresAt, mfaVerified).Scan(&session.ID)
	if err != nil {
		return Session{}, fmt.Errorf("insert session: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, action, resource_type, resource_id)
		VALUES ($1, 'auth.login.succeeded', 'session', $2)
	`, user.ID, session.ID); err != nil {
		return Session{}, fmt.Errorf("audit successful login: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Session{}, fmt.Errorf("commit session transaction: %w", err)
	}
	return session, nil
}

// ViewerSession checks the original credential without writing last_seen_at
// for autonomous heartbeats or loading the password hash and CSRF secret.
func (store *Store) ViewerSession(ctx context.Context, id string, digest [32]byte) (Session, error) {
	var s Session
	err := store.pool.QueryRow(ctx, `SELECT s.id::text, u.id::text, u.platform_role,
            u.mfa_enabled_at IS NOT NULL, s.mfa_verified_at IS NOT NULL
        FROM sessions s JOIN users u ON u.id=s.user_id
        WHERE s.id=$1 AND s.token_hash=$2 AND s.revoked_at IS NULL
          AND s.expires_at > clock_timestamp() AND u.status='active'`, id, digest[:]).
		Scan(&s.ID, &s.User.ID, &s.User.PlatformRole, &s.User.MFAEnabled, &s.MFAVerified)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, err
	}
	s.Memberships, err = store.Memberships(ctx, s.User.ID)
	return s, err
}

func (store *Store) SessionByToken(ctx context.Context, token string) (Session, error) {
	tokenHash := sha256.Sum256([]byte(token))
	var session Session
	err := store.pool.QueryRow(ctx, `
		UPDATE sessions
		SET last_seen_at = now()
		FROM users
		WHERE sessions.token_hash = $1
		  AND sessions.user_id = users.id
		  AND sessions.revoked_at IS NULL
		  AND sessions.expires_at > now()
		  AND users.status = 'active'
		RETURNING sessions.id::text,
		          sessions.csrf_hash,
		          sessions.expires_at,
		          users.id::text,
		          users.email::text,
		          users.display_name,
		          COALESCE(users.password_hash, ''),
		          users.status,
		          users.platform_role,
		          (users.mfa_enabled_at IS NOT NULL), users.auth_version,
		          (sessions.mfa_verified_at IS NOT NULL)
	`, tokenHash[:]).Scan(
		&session.ID,
		&session.CSRFHash,
		&session.ExpiresAt,
		&session.User.ID,
		&session.User.Email,
		&session.User.DisplayName,
		&session.User.PasswordHash,
		&session.User.Status,
		&session.User.PlatformRole,
		&session.User.MFAEnabled,
		&session.User.AuthVersion,
		&session.MFAVerified,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, fmt.Errorf("resolve session: %w", err)
	}

	session.Memberships, err = store.Memberships(ctx, session.User.ID)
	if err != nil {
		return Session{}, err
	}
	return session, nil
}

// RenewSession replaces both secrets in place. The session ID and initial MFA
// verification are preserved so revocation cannot miss a concurrent renewal.
// Rechecking the old CSRF hash under lock allows just one rotation per token.
func (store *Store) RenewSession(ctx context.Context, session Session, tokenHash, csrfHash []byte, ttl time.Duration) (time.Time, error) {
	var expiry time.Time
	err := pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		if err := lockLogin(ctx, tx, session.User); err != nil {
			return err
		}
		var created, previous time.Time
		err := tx.QueryRow(ctx, `SELECT created_at, expires_at FROM sessions
			WHERE id=$1 AND user_id=$2 AND csrf_hash=$3 AND revoked_at IS NULL
			AND expires_at>clock_timestamp() AND (mfa_verified_at IS NOT NULL)=$4 FOR UPDATE`,
			session.ID, session.User.ID, session.CSRFHash, session.MFAVerified).Scan(&created, &previous)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var now time.Time
		if err := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
			return err
		}
		if !previous.After(now) {
			return ErrNotFound
		}
		expiry = now.Add(ttl)
		limit := created.Add(min(2*ttl, 7*24*time.Hour))
		if expiry.After(limit) {
			expiry = limit
		}
		if !expiry.After(previous) {
			return ErrConflict
		}
		if _, err = tx.Exec(ctx, `UPDATE sessions SET token_hash=$2, csrf_hash=$3, expires_at=$4, last_seen_at=$5 WHERE id=$1`, session.ID, tokenHash, csrfHash, expiry, now); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO audit_log(actor_user_id,action,resource_type,resource_id) VALUES ($1,'auth.session.renewed','session',$2)`, session.User.ID, session.ID)
		return err
	})
	if err != nil {
		return time.Time{}, err
	}
	return expiry.UTC(), nil
}

func (store *Store) RevokeSession(ctx context.Context, session Session) error {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin revoke transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `
		UPDATE sessions
		SET revoked_at = now()
		WHERE id = $1 AND revoked_at IS NULL
	`, session.ID); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, action, resource_type, resource_id)
		VALUES ($1, 'auth.logout', 'session', $2)
	`, session.User.ID, session.ID); err != nil {
		return fmt.Errorf("audit logout: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit revoke transaction: %w", err)
	}
	return nil
}

func (store *Store) CreatePlatformAdmin(ctx context.Context, email, displayName, passwordHash string) (User, error) {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return User{}, fmt.Errorf("begin admin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	var user User
	err = tx.QueryRow(ctx, `
		INSERT INTO users (email, display_name, password_hash, platform_role)
		VALUES ($1, $2, $3, 'platform_admin')
		RETURNING id::text, email::text, display_name, password_hash, status, platform_role,
		          (mfa_enabled_at IS NOT NULL)
	`, email, displayName, passwordHash).Scan(
		&user.ID,
		&user.Email,
		&user.DisplayName,
		&user.PasswordHash,
		&user.Status,
		&user.PlatformRole,
		&user.MFAEnabled,
	)
	if err != nil {
		var postgresError *pgconn.PgError
		if errors.As(err, &postgresError) && postgresError.Code == "23505" {
			return User{}, ErrEmailConflict
		}
		return User{}, fmt.Errorf("insert platform admin: %w", err)
	}

	metadata, err := json.Marshal(map[string]string{"source": "apu-admin"})
	if err != nil {
		return User{}, fmt.Errorf("encode bootstrap audit metadata: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, action, resource_type, resource_id, metadata)
		VALUES ($1, 'identity.platform_admin.created', 'user', $1, $2)
	`, user.ID, string(metadata)); err != nil {
		return User{}, fmt.Errorf("audit platform admin creation: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return User{}, fmt.Errorf("commit admin transaction: %w", err)
	}
	return user, nil
}
