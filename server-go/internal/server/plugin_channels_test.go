package server

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/bots"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/pluginchannels"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/workspaces"
)

func pluginChatRig(t *testing.T) (*Server, *sql.DB, *bots.BotProfile) {
	t.Helper()
	ctx := context.Background()
	db, dir := openBotsServerTestDB(t)
	get := func() *sql.DB { return db }
	reg := bots.NewRegistry(get, dir)
	s := &Server{cfg: Config{DataDir: dir}, db: db, Bots: bots.NewOrchestrator(reg),
		Settings: &settings.Service{DB: get}, Workspaces: &workspaces.Service{DB: get}}
	if _, err := reg.EnsureDefaultBot(ctx, "th_main"); err != nil {
		t.Fatal(err)
	}
	for _, p := range [][2]string{{"llm", "custom"}, {"agent", "acp"}} {
		mustExec(t, db, `INSERT INTO providers (id, name, type, api_key, base_url, enabled, models, created_at, updated_at) VALUES (?, ?, ?, 'k', 'http://127.0.0.1:9/v1', 1, '[{"id":"m"}]', 'c', 'u')`, p[0], p[0], p[1])
	}
	model := "agent:m"
	b, err := reg.CreateBot(ctx, bots.CreateBotInput{Name: "Helper", Slug: "helper", Model: &model})
	if err != nil {
		t.Fatal(err)
	}
	return s, db, b
}

func pluginTurn(c pluginchannels.Chat) pluginchannels.Turn {
	return pluginchannels.Turn{Channel: "plugin:qq:qq", ChannelName: "QQ", Chat: c, Text: "[From: Ann] hello"}
}

func pluginFrame(t *testing.T, s *Server, model string, b *bots.BotProfile, turn pluginchannels.Turn) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse(s.pluginChatFrame("th1", model, b, turn))
	if err != nil {
		t.Fatal(err)
	}
	o, _ := jsonx.AsObject(v)
	data, ok := jsonx.AsObject(o.Val("data"))
	if o.Val("type") != "generate_response" || !ok {
		t.Fatalf("frame %v", o)
	}
	return data
}

// A conversation with other people in it carries nothing of the owner's: it is
// isolated and incognito from the start. The owner's own is an ordinary one.
func TestPluginChatThreadOfOthersIsIsolated(t *testing.T) {
	ctx := context.Background()
	s, db, bot := pluginChatRig(t)
	for _, c := range []struct {
		chat  pluginchannels.Chat
		guest bool
	}{
		{pluginchannels.Chat{Key: "1", Name: "Team", Kind: pluginchannels.Group, Bot: bot.ID}, true},
		{pluginchannels.Chat{Key: "2", Name: "Ann", Kind: pluginchannels.Private}, true},
		{pluginchannels.Chat{Key: "4", Name: "Team", Kind: pluginchannels.Group, Mine: true}, true}, // a group is never only the owner's
		{pluginchannels.Chat{Key: "3", Name: "Me", Kind: pluginchannels.Private, Mine: true}, false},
	} {
		id, err := s.pluginChatThread(ctx, pluginTurn(c.chat))
		if err != nil {
			t.Fatalf("%s: %v", c.chat.Name, err)
		}
		var title string
		var incognito int
		if err := db.QueryRow(`SELECT title, is_incognito FROM chat_threads WHERE id = ?`, id).Scan(&title, &incognito); err != nil {
			t.Fatal(err)
		}
		if got := threadIsolated(ctx, db, id); got != c.guest || (incognito == 1) != c.guest {
			t.Errorf("%s: isolated %v, incognito %d, want %v", c.chat.Name, got, incognito, c.guest)
		}
		if title != "QQ · "+c.chat.Name {
			t.Errorf("title %q", title)
		}
	}
}

func TestPluginChatBotIsTheChosenOne(t *testing.T) {
	ctx := context.Background()
	s, db, bot := pluginChatRig(t)
	if b, err := s.pluginChatBot(ctx, pluginchannels.Chat{}); err != nil || b == nil || !b.IsDefault {
		t.Fatalf("no bot chosen: %+v %v", b, err)
	}
	if b, err := s.pluginChatBot(ctx, pluginchannels.Chat{Bot: bot.ID}); err != nil || b == nil || b.ID != bot.ID {
		t.Fatalf("the chosen bot: %+v %v", b, err)
	}
	// Somebody else's persona must not answer in its place.
	mustExec(t, db, `UPDATE bots SET enabled = 0 WHERE id = ?`, bot.ID)
	if b, err := s.pluginChatBot(ctx, pluginchannels.Chat{Bot: bot.ID}); err == nil {
		t.Fatalf("a bot that is off answers: %+v", b)
	}
	if b, err := s.pluginChatBot(ctx, pluginchannels.Chat{Bot: "gone"}); err == nil {
		t.Fatalf("a deleted bot answers: %+v", b)
	}
}

// Alma cannot take an agent's own tools away, so a chat without tools runs on
// a plain model or not at all.
func TestPluginChatWithoutToolsNeverRunsOnAnAgent(t *testing.T) {
	ctx := context.Background()
	s, db, bot := pluginChatRig(t)
	id, err := s.pluginChatThread(ctx, pluginTurn(pluginchannels.Chat{Key: "1", Name: "Team", Kind: pluginchannels.Group, Bot: bot.ID}))
	if err != nil {
		t.Fatal(err)
	}
	if m, err := s.pluginChatModel(ctx, db, id, bot, true); err != nil || m != "agent:m" {
		t.Fatalf("with tools: %q %v", m, err)
	}
	if m, err := s.pluginChatModel(ctx, db, id, bot, false); err == nil {
		t.Fatalf("without tools it runs on %q", m)
	} else if !strings.Contains(err.Error(), "agent:m") {
		t.Fatalf("the reason names no model: %v", err)
	}
	mustExec(t, db, `INSERT OR REPLACE INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', '{"chat":{"defaultModel":"llm:m"}}', 'x', 'x')`)
	if m, err := s.pluginChatModel(ctx, db, id, bot, false); err != nil || m != "llm:m" {
		t.Fatalf("with a plain default model: %q %v", m, err)
	}
}

func TestPluginChatFrame(t *testing.T) {
	s, _, bot := pluginChatRig(t)
	others := pluginFrame(t, s, "llm:m", bot, pluginTurn(pluginchannels.Chat{Key: "1", Name: "Team", Kind: pluginchannels.Group}))
	guide, _ := others.Val("ephemeralContext").(string)
	if others.Val("noTools") != true || others.Val("source") != pluginchannels.Source || others.Has("botId") {
		t.Fatalf("a group's turn: %v", string(jsonx.Marshal(others)))
	}
	if !strings.Contains(guide, `"Helper"`) || !strings.Contains(guide, "PRIVACY FIREWALL") {
		t.Fatalf("a group's guide: %s", guide)
	}
	mine := pluginFrame(t, s, "llm:m", bot, pluginTurn(pluginchannels.Chat{Key: "3", Name: "Me", Kind: pluginchannels.Private, Mine: true, Tools: true}))
	guide, _ = mine.Val("ephemeralContext").(string)
	if mine.Has("noTools") || mine.Val("botId") != bot.ID || strings.Contains(guide, "PRIVACY FIREWALL") {
		t.Fatalf("the owner's turn: %v", string(jsonx.Marshal(mine)))
	}
}
