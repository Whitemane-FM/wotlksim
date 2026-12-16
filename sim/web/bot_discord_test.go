package main

import (
	"reflect"
	"testing"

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
