package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

func TestBuildBotCommands(t *testing.T) {
	cmds := buildBotCommands()
	byName := map[string]*discordgo.ApplicationCommand{}
	for _, c := range cmds {
		byName[c.Name] = c
	}
	for _, name := range []string{"character", "sim", "statweights"} {
		if byName[name] == nil {
			t.Fatalf("missing command %q", name)
		}
	}
	if len(cmds) != 3 {
		t.Fatalf("expected 3 commands, got %d", len(cmds))
	}

	charCmd := byName["character"]
	subByName := map[string]*discordgo.ApplicationCommandOption{}
	for _, opt := range charCmd.Options {
		if opt.Type != discordgo.ApplicationCommandOptionSubCommand {
			t.Errorf("character option %q: expected subcommand, got %v", opt.Name, opt.Type)
		}
		subByName[opt.Name] = opt
	}
	for _, name := range []string{"import", "list", "default", "delete"} {
		if subByName[name] == nil {
			t.Fatalf("missing character subcommand %q", name)
		}
	}
	if len(charCmd.Options) != 4 {
		t.Fatalf("expected 4 character subcommands, got %d", len(charCmd.Options))
	}

	importOpts := optionMap(subByName["import"].Options)
	if opt := importOpts["data"]; opt == nil || opt.Type != discordgo.ApplicationCommandOptionString || opt.Required {
		t.Errorf("character import data option = %+v, want optional string", opt)
	}
	if opt := importOpts["file"]; opt == nil || opt.Type != discordgo.ApplicationCommandOptionAttachment || opt.Required {
		t.Errorf("character import file option = %+v, want optional attachment", opt)
	}

	for _, sub := range []string{"default", "delete"} {
		opt := optionMap(subByName[sub].Options)["name"]
		if opt == nil {
			t.Fatalf("character %s missing name option", sub)
		}
		if opt.Type != discordgo.ApplicationCommandOptionString {
			t.Errorf("character %s name type = %v, want string", sub, opt.Type)
		}
		if !opt.Required {
			t.Errorf("character %s name option must be required", sub)
		}
		if !opt.Autocomplete {
			t.Errorf("character %s name option must have autocomplete", sub)
		}
	}

	for _, name := range []string{"sim", "statweights"} {
		opts := optionMap(byName[name].Options)
		if len(opts) != 1 {
			t.Errorf("%s: expected exactly 1 option, got %d", name, len(opts))
		}
		opt := opts["character"]
		if opt == nil {
			t.Fatalf("%s missing character option", name)
		}
		if opt.Type != discordgo.ApplicationCommandOptionString {
			t.Errorf("%s character type = %v, want string", name, opt.Type)
		}
		if opt.Required {
			t.Errorf("%s character option must be optional", name)
		}
		if !opt.Autocomplete {
			t.Errorf("%s character option must have autocomplete", name)
		}
	}
}

func optionMap(opts []*discordgo.ApplicationCommandOption) map[string]*discordgo.ApplicationCommandOption {
	m := make(map[string]*discordgo.ApplicationCommandOption, len(opts))
	for _, opt := range opts {
		m[opt.Name] = opt
	}
	return m
}

func TestClampDiscordContent(t *testing.T) {
	t.Run("short unchanged", func(t *testing.T) {
		if got := clampDiscordContent("hello"); got != "hello" {
			t.Fatalf("clampDiscordContent() = %q, want %q", got, "hello")
		}
	})
	t.Run("exact limit unchanged", func(t *testing.T) {
		in := strings.Repeat("a", maxDiscordMessageRunes)
		if got := clampDiscordContent(in); got != in {
			t.Fatalf("clampDiscordContent() modified content at exact limit (len=%d)", utf8.RuneCountInString(got))
		}
	})
	t.Run("long ASCII clamped", func(t *testing.T) {
		in := strings.Repeat("a", maxDiscordMessageRunes+500)
		got := clampDiscordContent(in)
		if n := utf8.RuneCountInString(got); n != maxDiscordMessageRunes {
			t.Fatalf("clamped rune count = %d, want %d", n, maxDiscordMessageRunes)
		}
		if !strings.HasSuffix(got, discordTruncationSuffix) {
			t.Fatalf("clamped content missing truncation suffix")
		}
		if !utf8.ValidString(got) {
			t.Fatalf("clamped content is not valid UTF-8")
		}
	})
	t.Run("multibyte runes not split", func(t *testing.T) {
		const prefix = "Zażółć gęślą jaźń "
		in := strings.Repeat(prefix, 300)
		got := clampDiscordContent(in)
		if n := utf8.RuneCountInString(got); n != maxDiscordMessageRunes {
			t.Fatalf("clamped rune count = %d, want %d", n, maxDiscordMessageRunes)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("clamped content is not valid UTF-8")
		}
		wantPrefix := string([]rune(in)[:maxDiscordMessageRunes-utf8.RuneCountInString(discordTruncationSuffix)])
		if !strings.HasPrefix(got, wantPrefix) || !strings.HasSuffix(got, discordTruncationSuffix) {
			t.Fatalf("clamped content did not preserve rune prefix and suffix")
		}
	})
}

func TestAttachmentTooLargeMessage(t *testing.T) {
	withURL := attachmentTooLargeMessage("https://sim.example.com/")
	if !strings.Contains(withURL, "https://sim.example.com/wotlksim/characters/") {
		t.Fatalf("message = %q, want characters URL", withURL)
	}
	withoutURL := attachmentTooLargeMessage("")
	if !strings.Contains(withoutURL, "web page") {
		t.Fatalf("message = %q, want generic web page hint", withoutURL)
	}
}

func TestApplyDiscordAttachmentTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(make([]byte, maxBotAttachmentBytes+1))
	}))
	defer srv.Close()

	data := discordgo.ApplicationCommandInteractionData{
		Options: []*discordgo.ApplicationCommandInteractionDataOption{{
			Name:  "file",
			Type:  discordgo.ApplicationCommandOptionAttachment,
			Value: "att-1",
		}},
		Resolved: &discordgo.ApplicationCommandInteractionDataResolved{
			Attachments: map[string]*discordgo.MessageAttachment{
				"att-1": {ID: "att-1", URL: srv.URL},
			},
		},
	}
	cmd := BotCommand{Name: "character import", Options: map[string]string{}}
	err := applyDiscordAttachment(context.Background(), &cmd, data, "https://sim.example.com/")
	if err == nil {
		t.Fatal("expected too-large error")
	}
	if !strings.Contains(err.Error(), "https://sim.example.com/wotlksim/characters/") {
		t.Fatalf("error = %q, want characters URL", err.Error())
	}
}

func TestDownloadDiscordAttachmentHonorsContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := downloadDiscordAttachment(ctx, srv.URL)
	if err == nil {
		t.Fatal("expected context deadline error")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("download blocked for %v after context deadline", elapsed)
	}
}

func TestResolveBotCommand(t *testing.T) {
	t.Run("character default", func(t *testing.T) {
		data := discordgo.ApplicationCommandInteractionData{
			Name: "character",
			Options: []*discordgo.ApplicationCommandInteractionDataOption{{
				Name: "default",
				Type: discordgo.ApplicationCommandOptionSubCommand,
				Options: []*discordgo.ApplicationCommandInteractionDataOption{{
					Name:  "name",
					Type:  discordgo.ApplicationCommandOptionString,
					Value: "Survikrowa",
				}},
			}},
		}
		got := resolveBotCommand(data)
		want := BotCommand{Name: "character default", Options: map[string]string{"name": "Survikrowa"}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("resolveBotCommand() = %+v, want %+v", got, want)
		}
	})

	t.Run("sim character option", func(t *testing.T) {
		data := discordgo.ApplicationCommandInteractionData{
			Name: "sim",
			Options: []*discordgo.ApplicationCommandInteractionDataOption{{
				Name:  "character",
				Type:  discordgo.ApplicationCommandOptionString,
				Value: "Foo",
			}},
		}
		got := resolveBotCommand(data)
		if got.Name != "sim" {
			t.Fatalf("Name = %q, want %q", got.Name, "sim")
		}
		if got.Options["character"] != "Foo" {
			t.Fatalf("Options[character] = %q, want %q", got.Options["character"], "Foo")
		}
	})

	t.Run("character import data option", func(t *testing.T) {
		const payload = `{"name":"Survikrowa"}`
		data := discordgo.ApplicationCommandInteractionData{
			Name: "character",
			Options: []*discordgo.ApplicationCommandInteractionDataOption{{
				Name: "import",
				Type: discordgo.ApplicationCommandOptionSubCommand,
				Options: []*discordgo.ApplicationCommandInteractionDataOption{{
					Name:  "data",
					Type:  discordgo.ApplicationCommandOptionString,
					Value: payload,
				}},
			}},
		}
		got := resolveBotCommand(data)
		if got.Name != "character import" {
			t.Fatalf("Name = %q, want %q", got.Name, "character import")
		}
		if got.Options["data"] != payload {
			t.Fatalf("Options[data] = %q, want %q", got.Options["data"], payload)
		}
	})
}
