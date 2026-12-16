package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/wowsims/wotlk/sim/core/proto"
)

const (
	botTestGuildID   = "g1"
	botTestPublicURL = "https://sim.example.com"
)

type fakeSimSubmitter struct {
	calls          int
	lastCtx        context.Context
	lastRun        func(func(*proto.ProgressMetrics)) (any, error)
	lastOnProgress func(*proto.ProgressMetrics)
	outcome        SimOutcome
	progress       *proto.ProgressMetrics
}

func (f *fakeSimSubmitter) Submit(ctx context.Context, run func(progress func(*proto.ProgressMetrics)) (any, error), onProgress func(*proto.ProgressMetrics)) <-chan SimOutcome {
	f.calls++
	f.lastCtx = ctx
	f.lastRun = run
	f.lastOnProgress = onProgress
	if f.progress != nil && onProgress != nil {
		onProgress(f.progress)
	}
	out := make(chan SimOutcome, 1)
	out <- f.outcome
	return out
}

type botTestEnv struct {
	svc     *BotService
	chars   *CharacterService
	store   *Store
	catalog *SpecDefaultsCatalog
	queue   *fakeSimSubmitter
}

func newBotTestEnv(t *testing.T) *botTestEnv {
	t.Helper()
	store := openTestStore(t)
	catalog := mustLoadCatalog(t)
	chars := NewCharacterService(store, catalog)
	queue := &fakeSimSubmitter{}
	svc := NewBotService(Config{
		DiscordGuildID: botTestGuildID,
		PublicURL:      botTestPublicURL,
	}, chars, catalog, queue)
	env := &botTestEnv{
		svc:     svc,
		chars:   chars,
		store:   store,
		catalog: catalog,
		queue:   queue,
	}
	env.addUser(t, "u1")
	return env
}

func (e *botTestEnv) addUser(t *testing.T, id string) {
	t.Helper()
	if _, err := e.store.UpsertUser(context.Background(), id, id, ""); err != nil {
		t.Fatalf("UpsertUser(%q): %v", id, err)
	}
}

func (e *botTestEnv) importCharacter(t *testing.T, userID, addonJSON string) BotResponse {
	t.Helper()
	resp, err := e.svc.HandleCommand(context.Background(), BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: userID,
		Name:          "character import",
		Options:       map[string]string{"data": addonJSON},
	}, nil)
	if err != nil {
		t.Fatalf("character import: %v", err)
	}
	return resp
}

func responseText(resp BotResponse) string {
	var b strings.Builder
	b.WriteString(resp.Content)
	for _, embed := range resp.Embeds {
		b.WriteString("\n")
		b.WriteString(embed.Title)
		b.WriteString("\n")
		b.WriteString(embed.Description)
		b.WriteString("\n")
		b.WriteString(embed.URL)
		for _, field := range embed.Fields {
			b.WriteString("\n")
			b.WriteString(field.Name)
			b.WriteString(": ")
			b.WriteString(field.Value)
		}
	}
	return b.String()
}

func findEmbedField(embed BotEmbed, name string) (BotEmbedField, bool) {
	for _, field := range embed.Fields {
		if field.Name == name {
			return field, true
		}
	}
	return BotEmbedField{}, false
}

func requireEmbedField(t *testing.T, embed BotEmbed, name string) BotEmbedField {
	t.Helper()
	field, ok := findEmbedField(embed, name)
	if !ok {
		t.Fatalf("embed is missing field %q; fields = %+v", name, embed.Fields)
	}
	return field
}

func TestBotRejectsWrongGuildAndUnknownCommand(t *testing.T) {
	ctx := context.Background()
	env := newBotTestEnv(t)

	_, err := env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       "g2",
		DiscordUserID: "u1",
		Name:          "character list",
	}, nil)
	if err == nil || err.Error() != "unauthorized_guild" {
		t.Fatalf("wrong guild error = %v, want unauthorized_guild", err)
	}

	_, err = env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "not a command",
	}, nil)
	if err == nil || err.Error() != "unknown_command" {
		t.Fatalf("unknown command error = %v, want unknown_command", err)
	}

	_, err = env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "",
		Name:          "character list",
	}, nil)
	if err == nil || err.Error() != "missing_user" {
		t.Fatalf("missing user error = %v, want missing_user", err)
	}

	if env.queue.calls != 0 {
		t.Fatalf("SimSubmitter called %d times, want 0", env.queue.calls)
	}
}

func TestBotImportUsesAttachmentFallbackAndRequiresData(t *testing.T) {
	ctx := context.Background()
	env := newBotTestEnv(t)

	_, err := env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "character import",
	}, nil)
	if err == nil || err.Error() != "addon data is required" {
		t.Fatalf("empty import error = %v, want addon data is required", err)
	}

	attachment := strings.Replace(retPaladinAddonJSON, `"name": "Testpal"`, `"name": "Attachpal"`, 1)
	if attachment == retPaladinAddonJSON {
		t.Fatal("test fixture replacement failed")
	}
	resp, err := env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "character import",
		Options:       map[string]string{"attachment": attachment},
	}, nil)
	if err != nil {
		t.Fatalf("attachment import: %v", err)
	}
	if !strings.Contains(resp.Content, "Attachpal") || !strings.Contains(resp.Content, "Dodano") {
		t.Errorf("attachment import Content = %q, want added Attachpal", resp.Content)
	}
}

func TestBotImportListDefaultDelete(t *testing.T) {
	ctx := context.Background()
	env := newBotTestEnv(t)

	resp := env.importCharacter(t, "u1", retPaladinAddonJSON)
	if !strings.Contains(resp.Content, "Testpal") ||
		!strings.Contains(resp.Content, "Dodano") ||
		!strings.Contains(resp.Content, "domyślną") {
		t.Fatalf("first import Content = %q, want added Testpal as default", resp.Content)
	}
	text := responseText(resp)
	for _, raw := range []string{`"class"`, `"gear"`, `"talents"`, `"professions"`} {
		if strings.Contains(text, raw) {
			t.Errorf("import response leaks raw addon JSON token %q: %q", raw, text)
		}
	}

	resp = env.importCharacter(t, "u1", secondCharacterAddonJSON)
	if !strings.Contains(resp.Content, "Altpal") || !strings.Contains(resp.Content, "Dodano") {
		t.Fatalf("second import Content = %q, want added Altpal", resp.Content)
	}
	if strings.Contains(resp.Content, "Ustawiono jako domyślną") {
		t.Errorf("second import Content = %q, should not claim Altpal became default", resp.Content)
	}

	resp, err := env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "character list",
	}, nil)
	if err != nil {
		t.Fatalf("character list: %v", err)
	}
	lines := strings.Split(resp.Content, "\n")
	if len(lines) != 2 {
		t.Fatalf("character list = %q, want 2 lines", resp.Content)
	}
	for _, line := range lines {
		switch {
		case strings.Contains(line, "Testpal"):
			if !strings.Contains(line, "domyślna") {
				t.Errorf("Testpal line %q should mark default", line)
			}
		case strings.Contains(line, "Altpal"):
			if strings.Contains(line, "domyślna") {
				t.Errorf("Altpal line %q should not mark default", line)
			}
		default:
			t.Errorf("unexpected character list line %q", line)
		}
	}

	resp, err = env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "character default",
		Options:       map[string]string{"name": "altpal"},
	}, nil)
	if err != nil {
		t.Fatalf("character default: %v", err)
	}
	if !strings.Contains(resp.Content, "Altpal") || !strings.Contains(resp.Content, "Domyślna postać ustawiona na") {
		t.Errorf("character default Content = %q, want Altpal set as default", resp.Content)
	}

	resp, err = env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "character list",
	}, nil)
	if err != nil {
		t.Fatalf("character list after default: %v", err)
	}
	for _, line := range strings.Split(resp.Content, "\n") {
		if strings.Contains(line, "Altpal") && !strings.Contains(line, "domyślna") {
			t.Errorf("Altpal line %q should mark default", line)
		}
		if strings.Contains(line, "Testpal") && strings.Contains(line, "domyślna") {
			t.Errorf("Testpal line %q should no longer mark default", line)
		}
	}

	resp, err = env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "character delete",
		Options:       map[string]string{"name": "ALTPAL"},
	}, nil)
	if err != nil {
		t.Fatalf("character delete: %v", err)
	}
	if !strings.Contains(resp.Content, "Usunięto postać Altpal") {
		t.Errorf("character delete Content = %q, want removed Altpal", resp.Content)
	}

	resp, err = env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "character list",
	}, nil)
	if err != nil {
		t.Fatalf("character list after delete: %v", err)
	}
	if strings.Contains(resp.Content, "Altpal") || !strings.Contains(resp.Content, "Testpal") {
		t.Errorf("character list after delete = %q, want only Testpal", resp.Content)
	}
	if lines := strings.Split(resp.Content, "\n"); len(lines) != 1 {
		t.Errorf("character list after delete has %d lines, want 1", len(lines))
	}

	resp = env.importCharacter(t, "u1", retPaladinAddonJSON)
	if !strings.Contains(resp.Content, "Zaktualizowano") ||
		!strings.Contains(resp.Content, "Testpal") ||
		strings.Contains(resp.Content, "Dodano") {
		t.Errorf("re-import Content = %q, want updated Testpal", resp.Content)
	}
}

func TestBotDefaultCharacterUsedBySim(t *testing.T) {
	ctx := context.Background()
	env := newBotTestEnv(t)
	env.importCharacter(t, "u1", retPaladinAddonJSON)

	chars, err := env.chars.List(ctx, "u1")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(chars) != 1 {
		t.Fatalf("len(List) = %d, want 1", len(chars))
	}
	charID := chars[0].ID

	env.queue.outcome = SimOutcome{Result: &proto.RaidSimResult{
		RaidMetrics: &proto.RaidMetrics{
			Dps: &proto.DistributionMetrics{Avg: 1234.5},
			Hps: &proto.DistributionMetrics{Avg: 432.1},
		},
		AvgIterationDuration: 180,
	}}
	env.queue.progress = &proto.ProgressMetrics{CompletedIterations: 1, TotalIterations: 3}

	var progressMsgs []string
	resp, err := env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "sim",
	}, func(msg string) {
		progressMsgs = append(progressMsgs, msg)
	})
	if err != nil {
		t.Fatalf("sim: %v", err)
	}
	if env.queue.calls != 1 {
		t.Fatalf("SimSubmitter called %d times, want 1", env.queue.calls)
	}
	if env.queue.lastRun == nil {
		t.Fatal("SimSubmitter did not receive a run function")
	}
	if env.queue.lastCtx != ctx {
		t.Error("SimSubmitter did not receive the command context")
	}
	if len(progressMsgs) != 1 || progressMsgs[0] != "Postęp: 1/3" {
		t.Errorf("progress messages = %v, want [Postęp: 1/3]", progressMsgs)
	}

	if len(resp.Embeds) != 1 {
		t.Fatalf("len(Embeds) = %d, want 1", len(resp.Embeds))
	}
	embed := resp.Embeds[0]
	if !strings.Contains(embed.Title, "Testpal") || !strings.Contains(embed.Title, "RetributionPaladin") {
		t.Errorf("embed Title = %q, want Testpal and RetributionPaladin", embed.Title)
	}
	if got := requireEmbedField(t, embed, "DPS").Value; got != "1234.5" {
		t.Errorf("DPS field = %q, want 1234.5", got)
	}
	if _, ok := findEmbedField(embed, "HPS"); ok {
		t.Error("retribution paladin embed should not contain HPS")
	}
	if got := requireEmbedField(t, embed, "Czas walki").Value; got != "180.0 s" {
		t.Errorf("Czas walki field = %q, want 180.0 s", got)
	}
	if got := requireEmbedField(t, embed, "Iteracje").Value; got != "3000" {
		t.Errorf("Iteracje field = %q, want 3000", got)
	}
	wantURL := botTestPublicURL + "/wotlksim/retribution_paladin/?character=" + charID
	if embed.URL != wantURL {
		t.Errorf("embed URL = %q, want %q", embed.URL, wantURL)
	}

	env.addUser(t, "u2")
	_, err = env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u2",
		Name:          "sim",
	}, nil)
	if err == nil || err.Error() != "no default character; import a character first" {
		t.Fatalf("sim without default error = %v, want no default character", err)
	}
	if env.queue.calls != 1 {
		t.Errorf("SimSubmitter called %d times after no-default error, want 1", env.queue.calls)
	}
}

func TestBotSimUsesResolvedProfile(t *testing.T) {
	ctx := context.Background()
	env := newBotTestEnv(t)
	env.importCharacter(t, "u1", retPaladinAddonJSON)

	chars, err := env.chars.List(ctx, "u1")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(chars) != 1 {
		t.Fatalf("len(List) = %d, want 1", len(chars))
	}
	profileJSON := `{"player":{"name":"Testpal","class":"ClassPaladin"},"settings":{"iterations":100}}`
	resolvedJSON := `{"player":{"name":"Testpal","class":"ClassPaladin"},"settings":{"iterations":5000}}`
	if _, err := env.chars.UpdateProfile(ctx, "u1", chars[0].ID, profileJSON, resolvedJSON); err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}

	env.queue.outcome = SimOutcome{Result: &proto.RaidSimResult{
		RaidMetrics:          &proto.RaidMetrics{Dps: &proto.DistributionMetrics{Avg: 777.7}},
		AvgIterationDuration: 120,
	}}
	resp, err := env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "sim",
	}, nil)
	if err != nil {
		t.Fatalf("sim with resolved profile: %v", err)
	}
	if len(resp.Embeds) != 1 {
		t.Fatalf("len(Embeds) = %d, want 1", len(resp.Embeds))
	}
	embed := resp.Embeds[0]
	if got := requireEmbedField(t, embed, "Iteracje").Value; got != "5000" {
		t.Errorf("Iteracje field = %q, want 5000 from resolved profile", got)
	}
	if got := requireEmbedField(t, embed, "DPS").Value; got != "777.7" {
		t.Errorf("DPS field = %q, want 777.7", got)
	}
}

func TestBotSimRejectsUnknownCharacterOption(t *testing.T) {
	ctx := context.Background()
	env := newBotTestEnv(t)
	env.importCharacter(t, "u1", retPaladinAddonJSON)

	_, err := env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "sim",
		Options:       map[string]string{"character": "Nobody"},
	}, nil)
	if err == nil || err.Error() != "character not found" {
		t.Fatalf("unknown character sim error = %v, want character not found", err)
	}
	_, err = env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "statweights",
		Options:       map[string]string{"character": "Nobody"},
	}, nil)
	if err == nil || err.Error() != "character not found" {
		t.Fatalf("unknown character statweights error = %v, want character not found", err)
	}
	if env.queue.calls != 0 {
		t.Fatalf("SimSubmitter called %d times, want 0", env.queue.calls)
	}

	// Another user cannot address u1's character by name.
	env.addUser(t, "u2")
	for _, name := range []string{"character default", "character delete"} {
		_, err = env.svc.HandleCommand(ctx, BotCommand{
			GuildID:       botTestGuildID,
			DiscordUserID: "u2",
			Name:          name,
			Options:       map[string]string{"name": "Testpal"},
		}, nil)
		if err == nil || err.Error() != "character not found" {
			t.Errorf("%s cross-owner error = %v, want character not found", name, err)
		}
	}
}

func TestBotStatWeightsEmbed(t *testing.T) {
	ctx := context.Background()
	env := newBotTestEnv(t)
	env.importCharacter(t, "u1", retPaladinAddonJSON)

	retDef, err := env.catalog.ForSpec(int32(proto.Spec_SpecRetributionPaladin))
	if err != nil {
		t.Fatalf("ForSpec retribution: %v", err)
	}
	stats := make([]float64, 40)
	stats[proto.Stat_StatStrength] = 2.5
	stats[int32(retDef.EpReferenceStat)] = 1.0
	pseudo := make([]float64, 8)
	pseudo[proto.PseudoStat_PseudoStatMainHandDps] = 0.75
	env.queue.outcome = SimOutcome{Result: &proto.StatWeightsResult{
		Dps: &proto.StatWeightValues{EpValues: &proto.UnitStats{Stats: stats, PseudoStats: pseudo}},
	}}

	resp, err := env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "statweights",
	}, nil)
	if err != nil {
		t.Fatalf("statweights: %v", err)
	}
	if len(resp.Embeds) != 1 {
		t.Fatalf("len(Embeds) = %d, want 1", len(resp.Embeds))
	}
	embed := resp.Embeds[0]
	if !strings.Contains(embed.Title, "Stat Weights") ||
		!strings.Contains(embed.Title, "Testpal") ||
		!strings.Contains(embed.Title, "RetributionPaladin") {
		t.Errorf("stat weights Title = %q", embed.Title)
	}
	refName := strings.TrimPrefix(proto.Stat_name[int32(retDef.EpReferenceStat)], "Stat")
	if !strings.Contains(embed.Description, "Strength: 2.50") {
		t.Errorf("Description = %q, want Strength: 2.50", embed.Description)
	}
	if !strings.Contains(embed.Description, refName+": 1.00") {
		t.Errorf("Description = %q, want %s: 1.00", embed.Description, refName)
	}
	if !strings.Contains(embed.Description, "MainHandDps: 0.75") {
		t.Errorf("Description = %q, want MainHandDps: 0.75", embed.Description)
	}
	if got := requireEmbedField(t, embed, "Referencja").Value; got != refName {
		t.Errorf("Referencja field = %q, want %q", got, refName)
	}

	// Tank sims select the Tps branch.
	env.importCharacter(t, "u1", protectionWarriorAddonJSON)
	tankDef, err := env.catalog.ForSpec(int32(proto.Spec_SpecProtectionWarrior))
	if err != nil {
		t.Fatalf("ForSpec protection warrior: %v", err)
	}
	tankStats := make([]float64, 40)
	tankStats[proto.Stat_StatStrength] = 4.25
	tankStats[int32(tankDef.EpReferenceStat)] = 1.5
	dpsStats := make([]float64, 40)
	dpsStats[proto.Stat_StatStrength] = 9.99
	env.queue.outcome = SimOutcome{Result: &proto.StatWeightsResult{
		Dps: &proto.StatWeightValues{EpValues: &proto.UnitStats{Stats: dpsStats}},
		Tps: &proto.StatWeightValues{EpValues: &proto.UnitStats{Stats: tankStats, PseudoStats: make([]float64, 8)}},
	}}
	resp, err = env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "statweights",
		Options:       map[string]string{"character": "tankwar"},
	}, nil)
	if err != nil {
		t.Fatalf("tank statweights: %v", err)
	}
	if len(resp.Embeds) != 1 {
		t.Fatalf("tank len(Embeds) = %d, want 1", len(resp.Embeds))
	}
	tankEmbed := resp.Embeds[0]
	if !strings.Contains(tankEmbed.Title, "Tankwar") || !strings.Contains(tankEmbed.Title, "ProtectionWarrior") {
		t.Errorf("tank stat weights Title = %q", tankEmbed.Title)
	}
	if !strings.Contains(tankEmbed.Description, "Strength: 4.25") {
		t.Errorf("tank Description = %q, want Strength: 4.25 from Tps", tankEmbed.Description)
	}
	if strings.Contains(tankEmbed.Description, "9.99") {
		t.Errorf("tank Description = %q, should not use Dps branch", tankEmbed.Description)
	}
	tankRefName := strings.TrimPrefix(proto.Stat_name[int32(tankDef.EpReferenceStat)], "Stat")
	if got := requireEmbedField(t, tankEmbed, "Referencja").Value; got != tankRefName {
		t.Errorf("tank Referencja field = %q, want %q", got, tankRefName)
	}

	// Healer sims select the Hps branch.
	healAddon := strings.Replace(retPaladinAddonJSON, `"name": "Testpal"`, `"name": "Healpal"`, 1)
	healAddon = strings.Replace(healAddon, `"talents": "050501-05-05232051203331302133231331"`, `"talents": "51-0-0"`, 1)
	env.importCharacter(t, "u1", healAddon)
	healDef, err := env.catalog.ForSpec(int32(proto.Spec_SpecHolyPaladin))
	if err != nil {
		t.Fatalf("ForSpec holy paladin: %v", err)
	}
	if !healDef.IsHealing || healDef.IsTank {
		t.Fatalf("holy paladin defaults IsHealing=%v IsTank=%v, want healer", healDef.IsHealing, healDef.IsTank)
	}
	hpsStats := make([]float64, 40)
	hpsStats[proto.Stat_StatIntellect] = 3.33
	hpsStatsDps := make([]float64, 40)
	hpsStatsDps[proto.Stat_StatIntellect] = 8.88
	env.queue.outcome = SimOutcome{Result: &proto.StatWeightsResult{
		Dps: &proto.StatWeightValues{EpValues: &proto.UnitStats{Stats: hpsStatsDps}},
		Hps: &proto.StatWeightValues{EpValues: &proto.UnitStats{Stats: hpsStats}},
	}}
	resp, err = env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "statweights",
		Options:       map[string]string{"character": "Healpal"},
	}, nil)
	if err != nil {
		t.Fatalf("healer statweights: %v", err)
	}
	healEmbed := resp.Embeds[0]
	if !strings.Contains(healEmbed.Description, "Intellect: 3.33") {
		t.Errorf("healer Description = %q, want Intellect: 3.33 from Hps", healEmbed.Description)
	}
	if strings.Contains(healEmbed.Description, "8.88") {
		t.Errorf("healer Description = %q, should not use Dps branch", healEmbed.Description)
	}
}

func TestBotQuickSimTankAndHealerEmbeds(t *testing.T) {
	ctx := context.Background()
	env := newBotTestEnv(t)
	env.importCharacter(t, "u1", protectionWarriorAddonJSON)

	env.queue.outcome = SimOutcome{Result: &proto.RaidSimResult{
		RaidMetrics: &proto.RaidMetrics{
			Dps: &proto.DistributionMetrics{Avg: 500.5},
			Hps: &proto.DistributionMetrics{Avg: 12.3},
			Parties: []*proto.PartyMetrics{{
				Players: []*proto.UnitMetrics{{
					Threat:        &proto.DistributionMetrics{Avg: 333.3},
					Dtps:          &proto.DistributionMetrics{Avg: 222.2},
					Tmi:           &proto.DistributionMetrics{Avg: 77.5},
					ChanceOfDeath: 0.125,
				}},
			}},
		},
		AvgIterationDuration: 120,
	}}
	resp, err := env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "sim",
	}, nil)
	if err != nil {
		t.Fatalf("tank sim: %v", err)
	}
	embed := resp.Embeds[0]
	if !strings.Contains(embed.Title, "Tankwar") || !strings.Contains(embed.Title, "ProtectionWarrior") {
		t.Errorf("tank Title = %q", embed.Title)
	}
	if got := requireEmbedField(t, embed, "DPS").Value; got != "500.5" {
		t.Errorf("tank DPS = %q, want 500.5", got)
	}
	if _, ok := findEmbedField(embed, "HPS"); ok {
		t.Error("tank embed should not contain HPS")
	}
	if got := requireEmbedField(t, embed, "TPS").Value; got != "333.3" {
		t.Errorf("tank TPS = %q, want 333.3", got)
	}
	if got := requireEmbedField(t, embed, "DTPS").Value; got != "222.2" {
		t.Errorf("tank DTPS = %q, want 222.2", got)
	}
	if got := requireEmbedField(t, embed, "TMI").Value; got != "77.5" {
		t.Errorf("tank TMI = %q, want 77.5", got)
	}
	if got := requireEmbedField(t, embed, "pDeath").Value; got != "12.5%" {
		t.Errorf("tank pDeath = %q, want 12.5%%", got)
	}

	// Missing Parties must not panic and should omit tank-only fields.
	env.queue.outcome = SimOutcome{Result: &proto.RaidSimResult{
		RaidMetrics:          &proto.RaidMetrics{Dps: &proto.DistributionMetrics{Avg: 600}},
		AvgIterationDuration: 90,
	}}
	resp, err = env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "sim",
	}, nil)
	if err != nil {
		t.Fatalf("tank sim without parties: %v", err)
	}
	embed = resp.Embeds[0]
	if got := requireEmbedField(t, embed, "DPS").Value; got != "600.0" {
		t.Errorf("DPS without parties = %q, want 600.0", got)
	}
	if _, ok := findEmbedField(embed, "TPS"); ok {
		t.Error("embed without parties should omit TPS")
	}

	// Nil RaidMetrics must not panic either.
	env.queue.outcome = SimOutcome{Result: &proto.RaidSimResult{}}
	resp, err = env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "sim",
	}, nil)
	if err != nil {
		t.Fatalf("tank sim with nil raid metrics: %v", err)
	}
	if got := requireEmbedField(t, resp.Embeds[0], "DPS").Value; got != "0.0" {
		t.Errorf("DPS with nil metrics = %q, want 0.0", got)
	}

	// Healer embed includes HPS.
	healEnv := newBotTestEnv(t)
	healAddon := strings.Replace(retPaladinAddonJSON, `"name": "Testpal"`, `"name": "Healpal"`, 1)
	healAddon = strings.Replace(healAddon, `"talents": "050501-05-05232051203331302133231331"`, `"talents": "51-0-0"`, 1)
	healEnv.importCharacter(t, "u1", healAddon)
	healEnv.queue.outcome = SimOutcome{Result: &proto.RaidSimResult{
		RaidMetrics: &proto.RaidMetrics{
			Dps: &proto.DistributionMetrics{Avg: 100},
			Hps: &proto.DistributionMetrics{Avg: 2500.5},
		},
		AvgIterationDuration: 180,
	}}
	resp, err = healEnv.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "sim",
	}, nil)
	if err != nil {
		t.Fatalf("healer sim: %v", err)
	}
	healEmbed := resp.Embeds[0]
	if !strings.Contains(healEmbed.Title, "Healpal") || !strings.Contains(healEmbed.Title, "HolyPaladin") {
		t.Errorf("healer Title = %q", healEmbed.Title)
	}
	if got := requireEmbedField(t, healEmbed, "HPS").Value; got != "2500.5" {
		t.Errorf("healer HPS = %q, want 2500.5", got)
	}
	if _, ok := findEmbedField(healEmbed, "TPS"); ok {
		t.Error("healer embed should not contain TPS")
	}
}

func TestBotSimPropagatesOutcomeError(t *testing.T) {
	ctx := context.Background()
	env := newBotTestEnv(t)
	env.importCharacter(t, "u1", retPaladinAddonJSON)
	env.queue.outcome = SimOutcome{Err: fmt.Errorf("boom")}

	_, err := env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "u1",
		Name:          "sim",
	}, nil)
	if err == nil || err.Error() != "boom" {
		t.Fatalf("sim outcome error = %v, want boom", err)
	}
}

func TestBotCharacterNamesAutocomplete(t *testing.T) {
	ctx := context.Background()
	env := newBotTestEnv(t)
	env.addUser(t, "u2")

	create := func(owner, name string) {
		t.Helper()
		if _, err := env.store.CreateCharacter(ctx, Character{
			OwnerDiscordID: owner,
			Name:           name,
			Class:          int32(proto.Class_ClassPaladin),
			Spec:           int32(proto.Spec_SpecRetributionPaladin),
			ProfileJSON:    `{"player":{"class":"ClassPaladin"}}`,
		}); err != nil {
			t.Fatalf("CreateCharacter(%q, %q): %v", owner, name, err)
		}
	}
	for _, name := range []string{"Gamma", "Beta", "Alphabet", "Alpha"} {
		create("u1", name)
	}
	for i := 1; i <= 25; i++ {
		create("u1", fmt.Sprintf("Bulk%02d", i))
	}
	create("u2", "Other")

	names, err := env.svc.CharacterNames(ctx, "u1", "alp")
	if err != nil {
		t.Fatalf("CharacterNames(alp): %v", err)
	}
	if len(names) != 2 || names[0] != "Alpha" || names[1] != "Alphabet" {
		t.Errorf("CharacterNames(alp) = %v, want [Alpha Alphabet]", names)
	}

	all, err := env.svc.CharacterNames(ctx, "u1", "")
	if err != nil {
		t.Fatalf("CharacterNames(empty): %v", err)
	}
	if len(all) != 25 {
		t.Errorf("len(CharacterNames(empty)) = %d, want 25", len(all))
	}
	if !sort.StringsAreSorted(all) {
		t.Errorf("CharacterNames(empty) = %v, want sorted", all)
	}
	for _, name := range all {
		if name == "Other" {
			t.Errorf("CharacterNames returned another user's character: %v", all)
		}
	}

	bulk, err := env.svc.CharacterNames(ctx, "u1", "BULK")
	if err != nil {
		t.Fatalf("CharacterNames(BULK): %v", err)
	}
	if len(bulk) != 25 {
		t.Errorf("len(CharacterNames(BULK)) = %d, want 25", len(bulk))
	}
	for _, name := range bulk {
		if !strings.HasPrefix(name, "Bulk") {
			t.Errorf("CharacterNames(BULK) contains %q", name)
		}
	}

	none, err := env.svc.CharacterNames(ctx, "u1", "other")
	if err != nil {
		t.Fatalf("CharacterNames(other): %v", err)
	}
	if len(none) != 0 {
		t.Errorf("CharacterNames(other) = %v, want none", none)
	}

	other, err := env.svc.CharacterNames(ctx, "u2", "")
	if err != nil {
		t.Fatalf("CharacterNames(u2): %v", err)
	}
	if len(other) != 1 || other[0] != "Other" {
		t.Errorf("CharacterNames(u2) = %v, want [Other]", other)
	}
}

func TestBotPromptsUnregisteredUserToLogIn(t *testing.T) {
	ctx := context.Background()
	env := newBotTestEnv(t)

	commands := []BotCommand{
		{Name: "character import", Options: map[string]string{"data": retPaladinAddonJSON}},
		{Name: "character list"},
		{Name: "character default", Options: map[string]string{"name": "Testpal"}},
		{Name: "character delete", Options: map[string]string{"name": "Testpal"}},
		{Name: "sim"},
		{Name: "statweights"},
	}
	for _, cmd := range commands {
		cmd.GuildID = botTestGuildID
		cmd.DiscordUserID = "never-logged-in"
		resp, err := env.svc.HandleCommand(ctx, cmd, nil)
		if err != nil {
			t.Fatalf("%s for unregistered user returned error: %v", cmd.Name, err)
		}
		if !strings.Contains(resp.Content, "zalogowany") || !strings.Contains(resp.Content, botTestPublicURL+"/wotlksim/characters/") {
			t.Errorf("%s response = %q, want login prompt with %s/wotlksim/characters/", cmd.Name, resp.Content, botTestPublicURL)
		}
	}

	if env.queue.calls != 0 {
		t.Fatalf("sim queue called %d times for unregistered user, want 0", env.queue.calls)
	}
	chars, err := env.chars.List(ctx, "never-logged-in")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(chars) != 0 {
		t.Fatalf("unregistered user has %d characters, want 0", len(chars))
	}

	// Autocomplete must not expose anything before login either.
	names, err := env.svc.CharacterNames(ctx, "never-logged-in", "")
	if err != nil {
		t.Fatalf("CharacterNames: %v", err)
	}
	if len(names) != 0 {
		t.Fatalf("CharacterNames for unregistered user = %v, want none", names)
	}

	// After a web login the same user can import through the bot.
	env.addUser(t, "never-logged-in")
	imported := env.importCharacter(t, "never-logged-in", retPaladinAddonJSON)
	if !strings.Contains(imported.Content, "Dodano postać") {
		t.Fatalf("import after login = %q, want Dodano postac", imported.Content)
	}
}

func TestBotLoginPromptWithoutPublicURL(t *testing.T) {
	ctx := context.Background()
	env := newBotTestEnv(t)
	env.svc.cfg.PublicURL = ""

	resp, err := env.svc.HandleCommand(ctx, BotCommand{
		GuildID:       botTestGuildID,
		DiscordUserID: "never-logged-in",
		Name:          "character list",
	}, nil)
	if err != nil {
		t.Fatalf("character list for unregistered user: %v", err)
	}
	if !strings.Contains(resp.Content, "Zaloguj się przez Discord") {
		t.Fatalf("response = %q, want login hint", resp.Content)
	}
	if strings.Contains(resp.Content, "http") {
		t.Fatalf("response = %q, should not contain a URL when PublicURL is empty", resp.Content)
	}
}
