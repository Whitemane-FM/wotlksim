package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("conflict")

type User struct {
	DiscordUserID      string
	Username           string
	Avatar             string
	DefaultCharacterID string // "" gdy brak
	CreatedAt          time.Time
}

type Session struct {
	TokenHash     string
	DiscordUserID string
	CSRFToken     string
	ExpiresAt     time.Time
}

type Character struct {
	ID                  string
	OwnerDiscordID      string
	Name                string
	Realm               string
	Class               int32 // proto.Class
	Spec                int32 // proto.Spec
	ProfileJSON         string
	ResolvedProfileJSON string
	AddonJSON           string
	CreatedAt           time.Time
	UpdatedAt           time.Time
	IsDefault           bool
}

type Store struct {
	db *sql.DB
}

const storeSchema = `
CREATE TABLE IF NOT EXISTS users (
  discord_user_id TEXT PRIMARY KEY,
  username TEXT NOT NULL,
  avatar TEXT NOT NULL DEFAULT '',
  default_character_id TEXT,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS characters (
  id TEXT PRIMARY KEY,
  owner_discord_id TEXT NOT NULL REFERENCES users(discord_user_id) ON DELETE CASCADE,
  name TEXT NOT NULL COLLATE NOCASE,
  realm TEXT NOT NULL DEFAULT '',
  class INTEGER NOT NULL,
  spec INTEGER NOT NULL,
  profile_json TEXT NOT NULL,
  resolved_profile_json TEXT NOT NULL DEFAULT '',
  addon_json TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  UNIQUE(owner_discord_id, name)
);
CREATE TABLE IF NOT EXISTS sessions (
  token_hash TEXT PRIMARY KEY,
  discord_user_id TEXT NOT NULL REFERENCES users(discord_user_id) ON DELETE CASCADE,
  csrf_token TEXT NOT NULL,
  expires_at INTEGER NOT NULL
);
`

func OpenStore(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create store directory: %w", err)
		}
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite store: %w", err)
	}
	// SQLite pragmas such as foreign_keys and busy_timeout are per-connection.
	// A single connection keeps the pragmas in effect and avoids SQLITE_BUSY
	// errors from concurrent writers within this process.
	db.SetMaxOpenConns(1)

	for _, stmt := range []string{
		"PRAGMA foreign_keys=ON",
		"PRAGMA journal_mode=WAL",
		"PRAGMA busy_timeout=5000",
		storeSchema,
	} {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return nil, fmt.Errorf("initialize sqlite store: %w", err)
		}
	}

	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func isUniqueConstraintError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func (s *Store) UpsertUser(ctx context.Context, discordUserID, username, avatar string) (User, error) {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO users (discord_user_id, username, avatar, created_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(discord_user_id) DO UPDATE SET
			username = excluded.username,
			avatar = excluded.avatar
	`, discordUserID, username, avatar, time.Now().UnixMilli())
	if err != nil {
		return User{}, fmt.Errorf("upsert user: %w", err)
	}
	return s.GetUser(ctx, discordUserID)
}

func (s *Store) GetUser(ctx context.Context, discordUserID string) (User, error) {
	var (
		u         User
		defaultID sql.NullString
		createdAt int64
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT discord_user_id, username, avatar, default_character_id, created_at
		FROM users
		WHERE discord_user_id = ?
	`, discordUserID).Scan(&u.DiscordUserID, &u.Username, &u.Avatar, &defaultID, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("get user: %w", err)
	}
	u.DefaultCharacterID = defaultID.String
	u.CreatedAt = time.UnixMilli(createdAt).UTC()
	return u, nil
}

func (s *Store) CreateSession(ctx context.Context, tokenHash, csrfToken, discordUserID string, expiresAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (token_hash, discord_user_id, csrf_token, expires_at)
		VALUES (?, ?, ?, ?)
	`, tokenHash, discordUserID, csrfToken, expiresAt.UnixMilli())
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

func (s *Store) GetSession(ctx context.Context, tokenHash string, now time.Time) (Session, error) {
	var (
		sess      Session
		expiresAt int64
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT token_hash, discord_user_id, csrf_token, expires_at
		FROM sessions
		WHERE token_hash = ? AND expires_at > ?
	`, tokenHash, now.UnixMilli()).Scan(&sess.TokenHash, &sess.DiscordUserID, &sess.CSRFToken, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, fmt.Errorf("get session: %w", err)
	}
	sess.ExpiresAt = time.UnixMilli(expiresAt).UTC()
	return sess, nil
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

func scanCharacter(scanner interface{ Scan(dest ...any) error }) (Character, error) {
	var (
		c         Character
		createdAt int64
		updatedAt int64
		isDefault int
	)
	err := scanner.Scan(
		&c.ID,
		&c.OwnerDiscordID,
		&c.Name,
		&c.Realm,
		&c.Class,
		&c.Spec,
		&c.ProfileJSON,
		&c.ResolvedProfileJSON,
		&c.AddonJSON,
		&createdAt,
		&updatedAt,
		&isDefault,
	)
	if err != nil {
		return Character{}, err
	}
	c.CreatedAt = time.UnixMilli(createdAt).UTC()
	c.UpdatedAt = time.UnixMilli(updatedAt).UTC()
	c.IsDefault = isDefault != 0
	return c, nil
}

const characterSelect = `
	SELECT c.id, c.owner_discord_id, c.name, c.realm, c.class, c.spec,
	       c.profile_json, c.resolved_profile_json, c.addon_json,
	       c.created_at, c.updated_at,
	       CASE WHEN u.default_character_id = c.id THEN 1 ELSE 0 END
	FROM characters c
	JOIN users u ON u.discord_user_id = c.owner_discord_id
`

func (s *Store) ListCharacters(ctx context.Context, ownerDiscordID string) ([]Character, error) {
	rows, err := s.db.QueryContext(ctx, characterSelect+`
		WHERE c.owner_discord_id = ?
		ORDER BY c.name
	`, ownerDiscordID)
	if err != nil {
		return nil, fmt.Errorf("list characters: %w", err)
	}
	defer rows.Close()

	chars := make([]Character, 0)
	for rows.Next() {
		c, err := scanCharacter(rows)
		if err != nil {
			return nil, fmt.Errorf("scan character: %w", err)
		}
		chars = append(chars, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list characters: %w", err)
	}
	return chars, nil
}

func (s *Store) GetCharacter(ctx context.Context, ownerDiscordID, id string) (Character, error) {
	c, err := scanCharacter(s.db.QueryRowContext(ctx, characterSelect+`
		WHERE c.owner_discord_id = ? AND c.id = ?
	`, ownerDiscordID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Character{}, ErrNotFound
	}
	if err != nil {
		return Character{}, fmt.Errorf("get character: %w", err)
	}
	return c, nil
}

func (s *Store) FindCharacterByName(ctx context.Context, ownerDiscordID, name string) (Character, error) {
	c, err := scanCharacter(s.db.QueryRowContext(ctx, characterSelect+`
		WHERE c.owner_discord_id = ? AND c.name = ?
	`, ownerDiscordID, name))
	if errors.Is(err, sql.ErrNoRows) {
		return Character{}, ErrNotFound
	}
	if err != nil {
		return Character{}, fmt.Errorf("find character by name: %w", err)
	}
	return c, nil
}

func insertCharacter(ctx context.Context, tx *sql.Tx, c Character) (Character, error) {
	now := time.Now()
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	if c.UpdatedAt.IsZero() {
		c.UpdatedAt = c.CreatedAt
	}

	_, err := tx.ExecContext(ctx, `
		INSERT INTO characters (
			id, owner_discord_id, name, realm, class, spec,
			profile_json, resolved_profile_json, addon_json,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, c.ID, c.OwnerDiscordID, c.Name, c.Realm, c.Class, c.Spec,
		c.ProfileJSON, c.ResolvedProfileJSON, c.AddonJSON,
		c.CreatedAt.UnixMilli(), c.UpdatedAt.UnixMilli())
	if err != nil {
		return Character{}, err
	}
	return c, nil
}

func (s *Store) CreateCharacter(ctx context.Context, c Character) (Character, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Character{}, fmt.Errorf("begin create character: %w", err)
	}
	defer tx.Rollback()

	created, err := insertCharacter(ctx, tx, c)
	if isUniqueConstraintError(err) {
		return Character{}, ErrConflict
	}
	if err != nil {
		return Character{}, fmt.Errorf("create character: %w", err)
	}

	var defaultID sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT default_character_id FROM users WHERE discord_user_id = ?
	`, created.OwnerDiscordID).Scan(&defaultID)
	if err != nil {
		return Character{}, fmt.Errorf("load user default character: %w", err)
	}

	if !defaultID.Valid || defaultID.String == "" {
		if _, err := tx.ExecContext(ctx, `
			UPDATE users SET default_character_id = ? WHERE discord_user_id = ?
		`, created.ID, created.OwnerDiscordID); err != nil {
			return Character{}, fmt.Errorf("set default character: %w", err)
		}
		created.IsDefault = true
	}

	if err := tx.Commit(); err != nil {
		return Character{}, fmt.Errorf("commit create character: %w", err)
	}
	return created, nil
}

func (s *Store) UpdateCharacter(ctx context.Context, c Character) (Character, error) {
	now := time.Now()
	res, err := s.db.ExecContext(ctx, `
		UPDATE characters SET
			name = ?,
			realm = ?,
			class = ?,
			spec = ?,
			profile_json = ?,
			resolved_profile_json = ?,
			addon_json = ?,
			updated_at = ?
		WHERE id = ? AND owner_discord_id = ?
	`, c.Name, c.Realm, c.Class, c.Spec,
		c.ProfileJSON, c.ResolvedProfileJSON, c.AddonJSON,
		now.UnixMilli(), c.ID, c.OwnerDiscordID)
	if isUniqueConstraintError(err) {
		return Character{}, ErrConflict
	}
	if err != nil {
		return Character{}, fmt.Errorf("update character: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return Character{}, fmt.Errorf("update character rows affected: %w", err)
	}
	if affected == 0 {
		return Character{}, ErrNotFound
	}
	return s.GetCharacter(ctx, c.OwnerDiscordID, c.ID)
}

func (s *Store) DeleteCharacter(ctx context.Context, ownerDiscordID, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete character: %w", err)
	}
	defer tx.Rollback()

	var defaultID sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT default_character_id FROM users WHERE discord_user_id = ?
	`, ownerDiscordID).Scan(&defaultID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("load user default character: %w", err)
	}

	res, err := tx.ExecContext(ctx, `
		DELETE FROM characters WHERE id = ? AND owner_discord_id = ?
	`, id, ownerDiscordID)
	if err != nil {
		return fmt.Errorf("delete character: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete character rows affected: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}

	if defaultID.Valid && defaultID.String == id {
		var nextID sql.NullString
		err := tx.QueryRowContext(ctx, `
			SELECT id FROM characters
			WHERE owner_discord_id = ?
			ORDER BY name
			LIMIT 1
		`, ownerDiscordID).Scan(&nextID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("pick next default character: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE users SET default_character_id = ? WHERE discord_user_id = ?
		`, nextID, ownerDiscordID); err != nil {
			return fmt.Errorf("set next default character: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete character: %w", err)
	}
	return nil
}

func (s *Store) SetDefaultCharacter(ctx context.Context, ownerDiscordID, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin set default character: %w", err)
	}
	defer tx.Rollback()

	var exists int
	err = tx.QueryRowContext(ctx, `
		SELECT 1 FROM characters WHERE id = ? AND owner_discord_id = ?
	`, id, ownerDiscordID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("check character ownership: %w", err)
	}

	res, err := tx.ExecContext(ctx, `
		UPDATE users SET default_character_id = ? WHERE discord_user_id = ?
	`, id, ownerDiscordID)
	if err != nil {
		return fmt.Errorf("set default character: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("set default character rows affected: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit set default character: %w", err)
	}
	return nil
}
