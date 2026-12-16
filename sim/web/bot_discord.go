package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

const (
	maxBotAttachmentBytes        = 1 << 20 // 1 MiB
	botAttachmentDownloadTimeout = 30 * time.Second
	botCommandTimeout            = 5 * time.Minute
	botAutocompleteTimeout       = 5 * time.Second
	maxDiscordMessageRunes       = 2000
	discordTruncationSuffix      = "\n… (truncated)"
)

var errBotAttachmentTooLarge = errors.New("attachment is too large")

// buildBotCommands returns the guild slash commands exposed by the bot.
func buildBotCommands() []*discordgo.ApplicationCommand {
	return []*discordgo.ApplicationCommand{
		{
			Name:        "character",
			Description: "Zarządzanie postaciami gracza",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Name:        "import",
					Description: "Import postaci z addonu WSE",
					Options: []*discordgo.ApplicationCommandOption{
						{
							Type:        discordgo.ApplicationCommandOptionString,
							Name:        "data",
							Description: "Dane JSON z addonu WSE",
						},
						{
							Type:        discordgo.ApplicationCommandOptionAttachment,
							Name:        "file",
							Description: "Plik JSON z addonu WSE",
						},
					},
				},
				{
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Name:        "list",
					Description: "Lista zapisanych postaci",
				},
				{
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Name:        "default",
					Description: "Ustaw domyślną postać",
					Options: []*discordgo.ApplicationCommandOption{
						{
							Type:         discordgo.ApplicationCommandOptionString,
							Name:         "name",
							Description:  "Nazwa postaci",
							Required:     true,
							Autocomplete: true,
						},
					},
				},
				{
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Name:        "delete",
					Description: "Usuń zapisaną postać",
					Options: []*discordgo.ApplicationCommandOption{
						{
							Type:         discordgo.ApplicationCommandOptionString,
							Name:         "name",
							Description:  "Nazwa postaci",
							Required:     true,
							Autocomplete: true,
						},
					},
				},
			},
		},
		{
			Name:        "sim",
			Description: "Uruchom Quick Sim postaci",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:         discordgo.ApplicationCommandOptionString,
					Name:         "character",
					Description:  "Nazwa postaci (domyślna, jeśli pominięta)",
					Required:     false,
					Autocomplete: true,
				},
			},
		},
		{
			Name:        "statweights",
			Description: "Oblicz stat weights postaci",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:         discordgo.ApplicationCommandOptionString,
					Name:         "character",
					Description:  "Nazwa postaci (domyślna, jeśli pominięta)",
					Required:     false,
					Autocomplete: true,
				},
			},
		},
	}
}

// resolveBotCommand maps slash command interaction data to a BotCommand.
func resolveBotCommand(data discordgo.ApplicationCommandInteractionData) BotCommand {
	cmd := BotCommand{
		Name:    data.Name,
		Options: map[string]string{},
	}
	if data.Name == "character" {
		for _, opt := range data.Options {
			if opt != nil && opt.Type == discordgo.ApplicationCommandOptionSubCommand {
				cmd.Name = "character " + opt.Name
				collectBotOptions(opt.Options, cmd.Options)
				return cmd
			}
		}
		return cmd
	}
	collectBotOptions(data.Options, cmd.Options)
	return cmd
}

func collectBotOptions(options []*discordgo.ApplicationCommandInteractionDataOption, out map[string]string) {
	for _, opt := range options {
		if opt == nil {
			continue
		}
		switch v := opt.Value.(type) {
		case string:
			out[opt.Name] = v
		case nil:
			// Options without a value (e.g. resolved attachments) are handled
			// by the adapter when needed.
		default:
			out[opt.Name] = fmt.Sprint(v)
		}
	}
}

// startDiscordBot connects the bot session and registers the guild slash
// commands. The returned session remains connected until Close is called.
func startDiscordBot(bot *BotService, cfg Config) (*discordgo.Session, error) {
	session, err := discordgo.New("Bot " + cfg.DiscordBotToken)
	if err != nil {
		return nil, err
	}

	session.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		handleDiscordInteraction(s, i, bot, cfg)
	})

	if err := session.Open(); err != nil {
		return nil, err
	}
	if session.State == nil || session.State.User == nil {
		_ = session.Close()
		return nil, errors.New("discord session has no application user")
	}

	commands := buildBotCommands()
	if _, err := session.ApplicationCommandBulkOverwrite(session.State.User.ID, cfg.DiscordGuildID, commands); err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("register guild commands: %w", err)
	}

	log.Printf("Discord bot connected; registered %d guild commands for guild %s", len(commands), cfg.DiscordGuildID)
	return session, nil
}

func handleDiscordInteraction(s *discordgo.Session, i *discordgo.InteractionCreate, bot *BotService, cfg Config) {
	if i == nil || i.Interaction == nil {
		return
	}
	switch i.Type {
	case discordgo.InteractionApplicationCommandAutocomplete:
		handleDiscordAutocomplete(s, i, bot, cfg)
	case discordgo.InteractionApplicationCommand:
		handleDiscordApplicationCommand(s, i, bot, cfg)
	}
}

func handleDiscordAutocomplete(s *discordgo.Session, i *discordgo.InteractionCreate, bot *BotService, cfg Config) {
	choices := []*discordgo.ApplicationCommandOptionChoice{}
	data, ok := i.Data.(discordgo.ApplicationCommandInteractionData)
	if ok && i.GuildID == cfg.DiscordGuildID {
		userID := botInteractionUserID(i)
		if userID != "" {
			query := ""
			if focused := findFocusedOption(data.Options); focused != nil && focused.Value != nil {
				query = fmt.Sprint(focused.Value)
			}
			ctx, cancel := context.WithTimeout(context.Background(), botAutocompleteTimeout)
			names, err := bot.CharacterNames(ctx, userID, query)
			cancel()
			if err != nil {
				log.Printf("Discord autocomplete failed: %v", err)
			} else {
				for _, name := range names {
					choices = append(choices, &discordgo.ApplicationCommandOptionChoice{
						Name:  name,
						Value: name,
					})
				}
			}
		}
	}

	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionApplicationCommandAutocompleteResult,
		Data: &discordgo.InteractionResponseData{
			Choices: choices,
		},
	}); err != nil {
		log.Printf("Discord autocomplete response failed: %v", err)
	}
}

func handleDiscordApplicationCommand(s *discordgo.Session, i *discordgo.InteractionCreate, bot *BotService, cfg Config) {
	data, ok := i.Data.(discordgo.ApplicationCommandInteractionData)
	if !ok {
		return
	}

	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
	}); err != nil {
		log.Printf("Discord defer response failed: %v", err)
		return
	}

	userID := botInteractionUserID(i)
	interaction := i.Interaction

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), botCommandTimeout)
		defer cancel()

		cmd := resolveBotCommand(data)
		cmd.GuildID = interaction.GuildID
		cmd.DiscordUserID = userID

		if err := applyDiscordAttachment(ctx, &cmd, data, attachmentPublicURL(bot, cfg)); err != nil {
			sendDiscordFollowupError(s, interaction, err)
			return
		}

		resp, err := bot.HandleCommand(ctx, cmd, nil)
		if err != nil {
			sendDiscordFollowupError(s, interaction, err)
			return
		}

		_, err = s.FollowupMessageCreate(interaction, true, &discordgo.WebhookParams{
			Content: clampDiscordContent(resp.Content),
			Embeds:  mapBotEmbeds(resp.Embeds),
		})
		if err != nil {
			log.Printf("Discord followup failed: %v", err)
		}
	}()
}

func sendDiscordFollowupError(s *discordgo.Session, interaction *discordgo.Interaction, err error) {
	if _, followupErr := s.FollowupMessageCreate(interaction, true, &discordgo.WebhookParams{
		Content: clampDiscordContent("Błąd: " + err.Error()),
	}); followupErr != nil {
		log.Printf("Discord error followup failed: %v", followupErr)
	}
}

// clampDiscordContent truncates content to Discord's 2000-rune message limit
// without splitting a multi-byte UTF-8 sequence.
func clampDiscordContent(content string) string {
	if utf8.RuneCountInString(content) <= maxDiscordMessageRunes {
		return content
	}
	limit := maxDiscordMessageRunes - utf8.RuneCountInString(discordTruncationSuffix)
	runes := []rune(content)
	return string(runes[:limit]) + discordTruncationSuffix
}

// attachmentPublicURL returns the configured public URL, preferring the
// BotService config when available.
func attachmentPublicURL(bot *BotService, cfg Config) string {
	if bot != nil && bot.cfg.PublicURL != "" {
		return strings.TrimRight(bot.cfg.PublicURL, "/")
	}
	return strings.TrimRight(cfg.PublicURL, "/")
}

func attachmentTooLargeMessage(publicURL string) string {
	msg := fmt.Sprintf("attachment is too large (limit %d bytes)", maxBotAttachmentBytes)
	publicURL = strings.TrimRight(publicURL, "/")
	if publicURL == "" {
		return msg + "; import via the web page instead"
	}
	return msg + "; import via the web page instead: " + publicURL + "/wotlksim/characters/"
}

func applyDiscordAttachment(ctx context.Context, cmd *BotCommand, data discordgo.ApplicationCommandInteractionData, publicURL string) error {
	fileOpt := findOptionByName(data.Options, "file")
	if fileOpt == nil {
		return nil
	}
	attachmentID, _ := fileOpt.Value.(string)
	if attachmentID == "" {
		return nil
	}
	if data.Resolved == nil || data.Resolved.Attachments == nil {
		return errors.New("attachment could not be resolved")
	}
	attachment := data.Resolved.Attachments[attachmentID]
	if attachment == nil {
		return errors.New("attachment not found")
	}

	content, err := downloadDiscordAttachment(ctx, attachment.URL)
	if err != nil {
		if errors.Is(err, errBotAttachmentTooLarge) {
			return errors.New(attachmentTooLargeMessage(publicURL))
		}
		return err
	}
	cmd.Options["attachment"] = content
	return nil
}

func downloadDiscordAttachment(ctx context.Context, url string) (string, error) {
	downloadCtx, cancel := context.WithTimeout(ctx, botAttachmentDownloadTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(downloadCtx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("download attachment: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("download attachment: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("download attachment: unexpected HTTP status %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBotAttachmentBytes+1))
	if err != nil {
		return "", fmt.Errorf("download attachment: %w", err)
	}
	if len(data) > maxBotAttachmentBytes {
		return "", errBotAttachmentTooLarge
	}
	return string(data), nil
}

func findFocusedOption(options []*discordgo.ApplicationCommandInteractionDataOption) *discordgo.ApplicationCommandInteractionDataOption {
	for _, opt := range options {
		if opt == nil {
			continue
		}
		if opt.Focused {
			return opt
		}
		if focused := findFocusedOption(opt.Options); focused != nil {
			return focused
		}
	}
	return nil
}

func findOptionByName(options []*discordgo.ApplicationCommandInteractionDataOption, name string) *discordgo.ApplicationCommandInteractionDataOption {
	for _, opt := range options {
		if opt == nil {
			continue
		}
		if opt.Name == name {
			return opt
		}
		if found := findOptionByName(opt.Options, name); found != nil {
			return found
		}
	}
	return nil
}

func botInteractionUserID(i *discordgo.InteractionCreate) string {
	if i.Member != nil && i.Member.User != nil {
		return i.Member.User.ID
	}
	if i.User != nil {
		return i.User.ID
	}
	return ""
}

func mapBotEmbeds(embeds []BotEmbed) []*discordgo.MessageEmbed {
	if len(embeds) == 0 {
		return nil
	}
	out := make([]*discordgo.MessageEmbed, 0, len(embeds))
	for _, embed := range embeds {
		var fields []*discordgo.MessageEmbedField
		if len(embed.Fields) > 0 {
			fields = make([]*discordgo.MessageEmbedField, 0, len(embed.Fields))
			for _, field := range embed.Fields {
				fields = append(fields, &discordgo.MessageEmbedField{
					Name:   field.Name,
					Value:  field.Value,
					Inline: field.Inline,
				})
			}
		}
		out = append(out, &discordgo.MessageEmbed{
			Title:       embed.Title,
			Description: embed.Description,
			URL:         embed.URL,
			Fields:      fields,
		})
	}
	return out
}
