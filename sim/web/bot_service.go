package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

type BotEmbedField struct {
	Name   string
	Value  string
	Inline bool
}

type BotEmbed struct {
	Title       string
	Description string
	URL         string
	Fields      []BotEmbedField
}

type BotResponse struct {
	Content string
	Embeds  []BotEmbed
}

type BotCommand struct {
	GuildID       string
	DiscordUserID string
	Name          string            // "character import", "character list", "character default", "character delete", "sim", "statweights"
	Options       map[string]string // np. "data", "attachment", "name", "character"
}

type SimSubmitter interface {
	Submit(ctx context.Context, run func(progress func(*proto.ProgressMetrics)) (any, error), onProgress func(*proto.ProgressMetrics)) <-chan SimOutcome
}

type BotService struct {
	cfg     Config
	chars   *CharacterService
	catalog *SpecDefaultsCatalog
	queue   SimSubmitter
	now     func() time.Time
}

func NewBotService(cfg Config, chars *CharacterService, catalog *SpecDefaultsCatalog, queue SimSubmitter) *BotService {
	return &BotService{
		cfg:     cfg,
		chars:   chars,
		catalog: catalog,
		queue:   queue,
		now:     time.Now,
	}
}

func (b *BotService) HandleCommand(ctx context.Context, cmd BotCommand, progress func(string)) (BotResponse, error) {
	if cmd.GuildID != b.cfg.DiscordGuildID {
		return BotResponse{}, errors.New("unauthorized_guild")
	}
	if cmd.DiscordUserID == "" {
		return BotResponse{}, errors.New("missing_user")
	}

	registered, err := b.chars.IsRegistered(ctx, cmd.DiscordUserID)
	if err != nil {
		return BotResponse{}, err
	}
	if !registered {
		return BotResponse{Content: b.notLoggedInMessage()}, nil
	}

	switch cmd.Name {
	case "character import":
		return b.handleCharacterImport(ctx, cmd)
	case "character list":
		return b.handleCharacterList(ctx, cmd)
	case "character default":
		return b.handleCharacterDefault(ctx, cmd)
	case "character delete":
		return b.handleCharacterDelete(ctx, cmd)
	case "sim":
		return b.handleSim(ctx, cmd, progress, false)
	case "statweights":
		return b.handleSim(ctx, cmd, progress, true)
	default:
		return BotResponse{}, errors.New("unknown_command")
	}
}

func (b *BotService) handleCharacterImport(ctx context.Context, cmd BotCommand) (BotResponse, error) {
	data := cmd.Options["data"]
	if data == "" {
		data = cmd.Options["attachment"]
	}
	if data == "" {
		return BotResponse{}, errors.New("addon data is required")
	}

	res, err := b.chars.ImportAddon(ctx, cmd.DiscordUserID, data)
	if err != nil {
		return BotResponse{}, err
	}
	c := res.Character
	className, specName := b.characterClassAndSpec(c)
	if res.Created {
		msg := fmt.Sprintf("Dodano postać %s (%s / %s).", c.Name, className, specName)
		if c.IsDefault {
			msg += " Ustawiono jako domyślną."
		}
		return BotResponse{Content: msg}, nil
	}
	return BotResponse{
		Content: fmt.Sprintf("Zaktualizowano postać %s (%s / %s).", c.Name, className, specName),
	}, nil
}

func (b *BotService) handleCharacterList(ctx context.Context, cmd BotCommand) (BotResponse, error) {
	chars, err := b.chars.List(ctx, cmd.DiscordUserID)
	if err != nil {
		return BotResponse{}, err
	}
	if len(chars) == 0 {
		return BotResponse{Content: "Nie masz jeszcze żadnych postaci. Użyj /character import."}, nil
	}

	lines := make([]string, 0, len(chars))
	for _, c := range chars {
		className, specName := b.characterClassAndSpec(c)
		line := fmt.Sprintf("%s — %s / %s", c.Name, className, specName)
		if c.IsDefault {
			line += " — domyślna"
		}
		lines = append(lines, line)
	}
	return BotResponse{Content: strings.Join(lines, "\n")}, nil
}

func (b *BotService) handleCharacterDefault(ctx context.Context, cmd BotCommand) (BotResponse, error) {
	c, err := b.findOwnCharacterByName(ctx, cmd.DiscordUserID, cmd.Options["name"])
	if err != nil {
		return BotResponse{}, err
	}
	if err := b.chars.SetDefault(ctx, cmd.DiscordUserID, c.ID); err != nil {
		return BotResponse{}, err
	}
	return BotResponse{
		Content: fmt.Sprintf("Domyślna postać ustawiona na %s.", c.Name),
	}, nil
}

func (b *BotService) handleCharacterDelete(ctx context.Context, cmd BotCommand) (BotResponse, error) {
	c, err := b.findOwnCharacterByName(ctx, cmd.DiscordUserID, cmd.Options["name"])
	if err != nil {
		return BotResponse{}, err
	}
	if err := b.chars.Delete(ctx, cmd.DiscordUserID, c.ID); err != nil {
		return BotResponse{}, err
	}
	return BotResponse{
		Content: fmt.Sprintf("Usunięto postać %s.", c.Name),
	}, nil
}

func (b *BotService) handleSim(ctx context.Context, cmd BotCommand, progress func(string), statWeights bool) (BotResponse, error) {
	c, err := b.selectCharacter(ctx, cmd)
	if err != nil {
		return BotResponse{}, err
	}

	def, err := b.catalog.ForSpec(c.Spec)
	if err != nil {
		return BotResponse{}, err
	}
	profile, err := ParseProfileJSON(c.ProfileJSON)
	if err != nil {
		return BotResponse{}, err
	}
	var resolved *proto.IndividualSimSettings
	if c.ResolvedProfileJSON != "" {
		resolved, err = ParseProfileJSON(c.ResolvedProfileJSON)
		if err != nil {
			return BotResponse{}, err
		}
	}

	seed := b.now().UnixNano()
	onProgress := func(p *proto.ProgressMetrics) {
		if progress != nil && p != nil {
			progress(fmt.Sprintf("Postęp: %d/%d", p.CompletedIterations, p.TotalIterations))
		}
	}

	if statWeights {
		req, err := BuildStatWeightsRequest(def, profile, resolved, seed)
		if err != nil {
			return BotResponse{}, err
		}
		run := func(p func(*proto.ProgressMetrics)) (any, error) {
			return RunStatWeightsRequest(ctx, req, p)
		}
		out := <-b.queue.Submit(ctx, run, onProgress)
		if out.Err != nil {
			return BotResponse{}, out.Err
		}
		res, ok := out.Result.(*proto.StatWeightsResult)
		if !ok || res == nil {
			return BotResponse{}, fmt.Errorf("unexpected stat weights result: %T", out.Result)
		}
		return b.statWeightsResponse(c, def, res), nil
	}

	req, err := BuildQuickSimRequest(def, profile, resolved, seed)
	if err != nil {
		return BotResponse{}, err
	}
	run := func(p func(*proto.ProgressMetrics)) (any, error) {
		return RunQuickSimRequest(ctx, req, p)
	}
	out := <-b.queue.Submit(ctx, run, onProgress)
	if out.Err != nil {
		return BotResponse{}, out.Err
	}
	res, ok := out.Result.(*proto.RaidSimResult)
	if !ok || res == nil {
		return BotResponse{}, fmt.Errorf("unexpected quick sim result: %T", out.Result)
	}
	return b.quickSimResponse(c, def, req, res), nil
}

func (b *BotService) quickSimResponse(c Character, def *SpecDefaults, req *proto.RaidSimRequest, res *proto.RaidSimResult) BotResponse {
	metrics := res.GetRaidMetrics()
	fields := []BotEmbedField{
		{Name: "DPS", Value: fmt.Sprintf("%.1f", metrics.GetDps().GetAvg())},
	}
	if def.IsHealing {
		fields = append(fields, BotEmbedField{
			Name:  "HPS",
			Value: fmt.Sprintf("%.1f", metrics.GetHps().GetAvg()),
		})
	}
	if def.IsTank {
		parties := metrics.GetParties()
		if len(parties) > 0 && parties[0] != nil && len(parties[0].GetPlayers()) > 0 && parties[0].GetPlayers()[0] != nil {
			player := parties[0].GetPlayers()[0]
			fields = append(fields,
				BotEmbedField{Name: "TPS", Value: fmt.Sprintf("%.1f", player.GetThreat().GetAvg())},
				BotEmbedField{Name: "DTPS", Value: fmt.Sprintf("%.1f", player.GetDtps().GetAvg())},
				BotEmbedField{Name: "TMI", Value: fmt.Sprintf("%.1f", player.GetTmi().GetAvg())},
				BotEmbedField{Name: "pDeath", Value: fmt.Sprintf("%.1f%%", player.GetChanceOfDeath()*100)},
			)
		}
	}
	fields = append(fields,
		BotEmbedField{Name: "Czas walki", Value: fmt.Sprintf("%.1f s", res.GetAvgIterationDuration())},
		BotEmbedField{Name: "Iteracje", Value: strconv.Itoa(int(req.GetSimOptions().GetIterations()))},
	)

	embed := BotEmbed{
		Title:  fmt.Sprintf("Quick Sim — %s (%s)", c.Name, displaySpecName(def.SpecName)),
		Fields: fields,
	}
	if b.cfg.PublicURL != "" {
		embed.URL = b.cfg.PublicURL + "/wotlksim/" + def.Directory + "/?character=" + c.ID
	}
	return BotResponse{Embeds: []BotEmbed{embed}}
}

func (b *BotService) statWeightsResponse(c Character, def *SpecDefaults, res *proto.StatWeightsResult) BotResponse {
	var values *proto.StatWeightValues
	switch {
	case def.IsHealing && !def.IsTank:
		values = res.GetHps()
	case def.IsTank:
		values = res.GetTps()
	default:
		values = res.GetDps()
	}

	stats := values.GetEpValues().GetStats()
	pseudoStats := values.GetEpValues().GetPseudoStats()

	lines := make([]string, 0, len(def.EpStats)+len(def.EpPseudoStats))
	for _, stat := range def.EpStats {
		lines = append(lines, fmt.Sprintf("%s: %.2f", statDisplayName(stat), statValueAt(stats, stat)))
	}
	for _, pseudoStat := range def.EpPseudoStats {
		lines = append(lines, fmt.Sprintf("%s: %.2f", pseudoStatDisplayName(pseudoStat), statValueAt(pseudoStats, pseudoStat)))
	}

	return BotResponse{Embeds: []BotEmbed{{
		Title:       fmt.Sprintf("Stat Weights — %s (%s)", c.Name, displaySpecName(def.SpecName)),
		Description: strings.Join(lines, "\n"),
		Fields: []BotEmbedField{{
			Name:  "Referencja",
			Value: statDisplayName(def.EpReferenceStat),
		}},
	}}}
}

func (b *BotService) selectCharacter(ctx context.Context, cmd BotCommand) (Character, error) {
	if name := strings.TrimSpace(cmd.Options["character"]); name != "" {
		return b.findOwnCharacterByName(ctx, cmd.DiscordUserID, name)
	}
	chars, err := b.chars.List(ctx, cmd.DiscordUserID)
	if err != nil {
		return Character{}, err
	}
	for _, c := range chars {
		if c.IsDefault {
			return c, nil
		}
	}
	return Character{}, errors.New("no default character; import a character first")
}

func (b *BotService) findOwnCharacterByName(ctx context.Context, discordUserID, name string) (Character, error) {
	chars, err := b.chars.List(ctx, discordUserID)
	if err != nil {
		return Character{}, err
	}
	name = strings.TrimSpace(name)
	for _, c := range chars {
		if strings.EqualFold(c.Name, name) {
			return c, nil
		}
	}
	return Character{}, errors.New("character not found")
}

// CharacterNames returns up to 25 of the user's character names matching query
// case-insensitively, sorted alphabetically, for Discord autocomplete.
func (b *BotService) CharacterNames(ctx context.Context, discordUserID, query string) ([]string, error) {
	chars, err := b.chars.List(ctx, discordUserID)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(query)
	names := make([]string, 0, len(chars))
	for _, c := range chars {
		if strings.Contains(strings.ToLower(c.Name), needle) {
			names = append(names, c.Name)
		}
	}
	sort.Strings(names)
	if len(names) > 25 {
		names = names[:25]
	}
	return names, nil
}

func (b *BotService) notLoggedInMessage() string {
	msg := "Nie jesteś jeszcze zalogowany w aplikacji. Zaloguj się przez Discord na stronie symulatora"
	if publicURL := strings.TrimRight(b.cfg.PublicURL, "/"); publicURL != "" {
		return msg + ": " + publicURL + "/wotlksim/characters/ — potem spróbuj ponownie."
	}
	return msg + ", a potem spróbuj ponownie."
}

func (b *BotService) characterClassAndSpec(c Character) (string, string) {
	className := displayClassName(c.Class)
	if def, err := b.catalog.ForSpec(c.Spec); err == nil {
		return className, displaySpecName(def.SpecName)
	}
	return className, displaySpecName(proto.Spec_name[c.Spec])
}

func displayClassName(class int32) string {
	return strings.TrimPrefix(proto.Class_name[class], "Class")
}

func displaySpecName(specName string) string {
	return strings.TrimPrefix(specName, "Spec")
}

func statDisplayName(stat int32) string {
	return strings.TrimPrefix(proto.Stat_name[stat], "Stat")
}

func pseudoStatDisplayName(pseudoStat int32) string {
	return strings.TrimPrefix(proto.PseudoStat_name[pseudoStat], "PseudoStat")
}

func statValueAt(values []float64, index int32) float64 {
	if index < 0 || int(index) >= len(values) {
		return 0
	}
	return values[index]
}
