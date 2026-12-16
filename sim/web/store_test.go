package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := OpenStore(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return s
}

func TestStoreUsersAndSessions(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	u, err := s.UpsertUser(ctx, "discord-1", "alice", "https://avatar/1.png")
	if err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	if u.DiscordUserID != "discord-1" || u.Username != "alice" || u.Avatar != "https://avatar/1.png" {
		t.Fatalf("unexpected user: %+v", u)
	}
	if u.DefaultCharacterID != "" {
		t.Fatalf("expected empty default character id, got %q", u.DefaultCharacterID)
	}
	if u.CreatedAt.IsZero() {
		t.Fatalf("expected non-zero CreatedAt")
	}

	// Upsert updates profile fields and preserves CreatedAt.
	u2, err := s.UpsertUser(ctx, "discord-1", "alice2", "https://avatar/2.png")
	if err != nil {
		t.Fatalf("UpsertUser update: %v", err)
	}
	if u2.Username != "alice2" || u2.Avatar != "https://avatar/2.png" {
		t.Fatalf("unexpected updated user: %+v", u2)
	}

	got, err := s.GetUser(ctx, "discord-1")
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if got.Username != "alice2" || got.Avatar != "https://avatar/2.png" {
		t.Fatalf("unexpected GetUser result: %+v", got)
	}

	if _, err := s.GetUser(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetUser missing: want ErrNotFound, got %v", err)
	}

	now := time.Now()
	expiresAt := now.Add(time.Hour)
	if err := s.CreateSession(ctx, "hash-1", "csrf-1", "discord-1", expiresAt); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	sess, err := s.GetSession(ctx, "hash-1", now)
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if sess.TokenHash != "hash-1" || sess.DiscordUserID != "discord-1" || sess.CSRFToken != "csrf-1" {
		t.Fatalf("unexpected session: %+v", sess)
	}

	if _, err := s.GetSession(ctx, "hash-1", expiresAt); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired session: want ErrNotFound, got %v", err)
	}
	if _, err := s.GetSession(ctx, "hash-1", expiresAt.Add(time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired session later: want ErrNotFound, got %v", err)
	}
	if _, err := s.GetSession(ctx, "missing", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing session: want ErrNotFound, got %v", err)
	}

	if err := s.DeleteSession(ctx, "hash-1"); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if _, err := s.GetSession(ctx, "hash-1", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted session: want ErrNotFound, got %v", err)
	}
}

func TestStoreCharacterOwnershipAndDefaults(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	if _, err := s.UpsertUser(ctx, "user-a", "alice", ""); err != nil {
		t.Fatalf("UpsertUser A: %v", err)
	}
	if _, err := s.UpsertUser(ctx, "user-b", "bob", ""); err != nil {
		t.Fatalf("UpsertUser B: %v", err)
	}

	first, err := s.CreateCharacter(ctx, Character{
		OwnerDiscordID: "user-a",
		Name:           "First",
		Realm:          "Whitemane",
		Class:          8,
		Spec:           1,
		ProfileJSON:    `{"a":1}`,
	})
	if err != nil {
		t.Fatalf("CreateCharacter first: %v", err)
	}
	if first.ID == "" {
		t.Fatalf("expected generated ID")
	}
	if !first.IsDefault {
		t.Fatalf("expected first character to be default")
	}

	second, err := s.CreateCharacter(ctx, Character{
		OwnerDiscordID: "user-a",
		Name:           "Second",
		ProfileJSON:    `{"b":2}`,
	})
	if err != nil {
		t.Fatalf("CreateCharacter second: %v", err)
	}
	if second.IsDefault {
		t.Fatalf("expected second character not to be default")
	}

	chars, err := s.ListCharacters(ctx, "user-a")
	if err != nil {
		t.Fatalf("ListCharacters: %v", err)
	}
	if len(chars) != 2 {
		t.Fatalf("expected 2 characters, got %d", len(chars))
	}
	defaults := map[string]bool{}
	for _, c := range chars {
		defaults[c.ID] = c.IsDefault
	}
	if !defaults[first.ID] || defaults[second.ID] {
		t.Fatalf("unexpected default flags: %+v", defaults)
	}

	if _, err := s.GetCharacter(ctx, "user-b", first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetCharacter cross-owner: want ErrNotFound, got %v", err)
	}

	if err := s.SetDefaultCharacter(ctx, "user-a", second.ID); err != nil {
		t.Fatalf("SetDefaultCharacter: %v", err)
	}
	got, err := s.GetCharacter(ctx, "user-a", second.ID)
	if err != nil {
		t.Fatalf("GetCharacter second: %v", err)
	}
	if !got.IsDefault {
		t.Fatalf("expected second character to be default after SetDefaultCharacter")
	}

	if err := s.DeleteCharacter(ctx, "user-a", second.ID); err != nil {
		t.Fatalf("DeleteCharacter default: %v", err)
	}
	gotFirst, err := s.GetCharacter(ctx, "user-a", first.ID)
	if err != nil {
		t.Fatalf("GetCharacter first: %v", err)
	}
	if !gotFirst.IsDefault {
		t.Fatalf("expected remaining character to become default")
	}
	user, err := s.GetUser(ctx, "user-a")
	if err != nil {
		t.Fatalf("GetUser A: %v", err)
	}
	if user.DefaultCharacterID != first.ID {
		t.Fatalf("expected default character id %q, got %q", first.ID, user.DefaultCharacterID)
	}
}

func TestStoreListCharactersEmptySerializesAsArray(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	if _, err := s.UpsertUser(ctx, "user-a", "alice", ""); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	chars, err := s.ListCharacters(ctx, "user-a")
	if err != nil {
		t.Fatalf("ListCharacters: %v", err)
	}
	if chars == nil {
		t.Fatal("ListCharacters returned nil slice, want empty non-nil slice")
	}
	if len(chars) != 0 {
		t.Fatalf("len(ListCharacters) = %d, want 0", len(chars))
	}
	data, err := json.Marshal(chars)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if string(data) != "[]" {
		t.Errorf("empty character list JSON = %s, want []", data)
	}
}

func TestStoreCharacterNameCaseInsensitiveAndConflict(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	if _, err := s.UpsertUser(ctx, "user-a", "alice", ""); err != nil {
		t.Fatalf("UpsertUser A: %v", err)
	}
	if _, err := s.UpsertUser(ctx, "user-b", "bob", ""); err != nil {
		t.Fatalf("UpsertUser B: %v", err)
	}

	if _, err := s.CreateCharacter(ctx, Character{
		OwnerDiscordID: "user-a",
		Name:           "Survikrowa",
		ProfileJSON:    `{}`,
	}); err != nil {
		t.Fatalf("CreateCharacter A: %v", err)
	}

	if _, err := s.CreateCharacter(ctx, Character{
		OwnerDiscordID: "user-a",
		Name:           "survikrowa",
		ProfileJSON:    `{}`,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate case-insensitive name: want ErrConflict, got %v", err)
	}

	found, err := s.FindCharacterByName(ctx, "user-a", "SURVIKROWA")
	if err != nil {
		t.Fatalf("FindCharacterByName: %v", err)
	}
	if found.Name != "Survikrowa" {
		t.Fatalf("unexpected found character: %+v", found)
	}

	if _, err := s.FindCharacterByName(ctx, "user-b", "SURVIKROWA"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("FindCharacterByName cross-owner: want ErrNotFound, got %v", err)
	}

	if _, err := s.CreateCharacter(ctx, Character{
		OwnerDiscordID: "user-b",
		Name:           "Survikrowa",
		ProfileJSON:    `{}`,
	}); err != nil {
		t.Fatalf("CreateCharacter B same name: %v", err)
	}
}

func TestStoreUpdateCharacterChecksOwner(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	if _, err := s.UpsertUser(ctx, "user-a", "alice", ""); err != nil {
		t.Fatalf("UpsertUser A: %v", err)
	}
	if _, err := s.UpsertUser(ctx, "user-b", "bob", ""); err != nil {
		t.Fatalf("UpsertUser B: %v", err)
	}

	c, err := s.CreateCharacter(ctx, Character{
		OwnerDiscordID: "user-a",
		Name:           "Survikrowa",
		ProfileJSON:    `{"v":1}`,
	})
	if err != nil {
		t.Fatalf("CreateCharacter: %v", err)
	}

	updated, err := s.UpdateCharacter(ctx, Character{
		ID:                  c.ID,
		OwnerDiscordID:      "user-a",
		Name:                "Survikrowa",
		ProfileJSON:         `{"v":2}`,
		ResolvedProfileJSON: `{"resolved":true}`,
		AddonJSON:           `{"addon":true}`,
	})
	if err != nil {
		t.Fatalf("UpdateCharacter: %v", err)
	}
	if updated.ProfileJSON != `{"v":2}` || updated.ResolvedProfileJSON != `{"resolved":true}` || updated.AddonJSON != `{"addon":true}` {
		t.Fatalf("unexpected updated character: %+v", updated)
	}
	if !updated.IsDefault {
		t.Fatalf("expected updated character to remain default")
	}

	_, err = s.UpdateCharacter(ctx, Character{
		ID:             c.ID,
		OwnerDiscordID: "user-b",
		Name:           "Hijacked",
		ProfileJSON:    `{"v":3}`,
	})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateCharacter cross-owner: want ErrNotFound, got %v", err)
	}

	// Original row must be unchanged.
	got, err := s.GetCharacter(ctx, "user-a", c.ID)
	if err != nil {
		t.Fatalf("GetCharacter after hijack attempt: %v", err)
	}
	if got.Name != "Survikrowa" || got.ProfileJSON != `{"v":2}` {
		t.Fatalf("character unexpectedly modified: %+v", got)
	}
}
