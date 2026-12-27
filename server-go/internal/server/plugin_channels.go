package server

// #382: chats that a plugin carries in (internal/pluginchannels). This file
// gives that service its conversations, its turns and the way back to Node.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/yetone/alma/server-go/internal/bots"
	"github.com/yetone/alma/server-go/internal/chanops"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nooutput"
	"github.com/yetone/alma/server-go/internal/pluginchannels"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

const (
	pluginTurnCap  = time.Hour // one turn, and the wait for one before it
	pluginTurnPoll = 300 * time.Millisecond
)

func (s *Server) newPluginChannels() *pluginchannels.Service {
	return pluginchannels.New(pluginchannels.Config{
		DB:        s.DB,
		Settings:  s.Settings.Stored,
		NewThread: s.pluginChatThread,
		Run:       s.pluginChatTurn,
		Send:      s.pluginChatSend,
		NewID:     rand.Text,
		Logf:      log.Printf,
	})
}

func (s *Server) registerPluginChannels(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/plugin-channels", g22IdleGroup, false, func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		if s.PluginChats == nil {
			return httpx.ErrDefer
		}
		httpx.JSON(w, r, http.StatusOK, s.PluginChats.Status())
		return nil
	})
}

// pluginChatSend has the plugin send one text (electron/server.ts,
// /__alma_go/pluginchannel-rt).
func (s *Server) pluginChatSend(ctx context.Context, o pluginchannels.Outgoing) error {
	body, err := json.Marshal(map[string]string{"channel": o.Channel, "account": o.Account, "chatId": o.ChatID,
		"kind": o.Kind, "text": o.Text, "replyTo": o.ReplyTo})
	if err != nil {
		return err
	}
	data, err := s.Bridge.PluginChannel(ctx, body)
	if err != nil {
		return err
	}
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	if !out.OK {
		return fmt.Errorf("the plugin could not send: %.200s", out.Error)
	}
	return nil
}

// pluginChatBot is the bot that answers in a chat.
func (s *Server) pluginChatBot(ctx context.Context, c pluginchannels.Chat) (*bots.BotProfile, error) {
	if s.Bots == nil {
		return nil, errors.New("bots are not ready")
	}
	if c.Bot == "" {
		return s.Bots.Registry.GetDefaultBot(ctx)
	}
	b, err := s.Bots.Registry.GetBot(ctx, c.Bot)
	switch {
	case err != nil:
		return nil, err
	case b == nil:
		return nil, errors.New("this chat's bot no longer exists: pick another one")
	case !b.Enabled:
		return nil, fmt.Errorf("this chat's bot %q is switched off", b.Name)
	}
	return b, nil
}

// pluginChatThread makes a chat's conversation. One with other people in it is
// isolated (no persona file, profile, memories or crew in its prompt) and
// incognito (nothing it says becomes a memory), or it is not made at all.
func (s *Server) pluginChatThread(ctx context.Context, t pluginchannels.Turn) (string, error) {
	db := s.DB()
	if db == nil {
		return "", errors.New("no database")
	}
	bot, err := s.pluginChatBot(ctx, t.Chat)
	if err != nil {
		return "", err
	}
	var model, workspace any
	if bot != nil && bot.Model != nil && *bot.Model != "" {
		model = qualifyBotModel(ctx, db, *bot.Model)
	}
	if bot != nil && !t.Chat.Guest() && bot.WorkspaceID != nil && *bot.WorkspaceID != "" {
		workspace = *bot.WorkspaceID
	}
	id, err := chanops.CreateThread(ctx, db, chanops.Cut16Lossy(t.ChannelName+" · "+t.Chat.Name, 80), model, workspace, nil)
	if err != nil || !t.Chat.Guest() {
		return id, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE "chat_threads" SET "is_incognito" = 1 WHERE "id" = ?`, id); err != nil {
		return "", err
	}
	meta, upd := jsonx.NewObject(), jsonx.NewObject()
	meta.Set("isolated", true)
	upd.Set("metadata", meta)
	if _, err := threadshttp.UpdateThread(tx, id, upd, true); err != nil {
		return "", err
	}
	return id, tx.Commit()
}

// pluginChatTurn runs one turn and returns the answer's text ("" for a bot
// that has nothing to say).
func (s *Server) pluginChatTurn(ctx context.Context, threadID string, t pluginchannels.Turn) (string, error) {
	if err := s.goReady(ctx); err != nil {
		return "", err
	}
	db := s.DB()
	if db == nil || s.Threads == nil || !s.Threads.Controls() {
		return "", errors.New("the server cannot run turns yet")
	}
	if t.Chat.Guest() && !threadIsolated(ctx, db, threadID) {
		return "", errors.New("this chat's conversation is no longer isolated: send /new there")
	}
	bot, err := s.pluginChatBot(ctx, t.Chat)
	if err != nil {
		return "", err
	}
	model, err := s.pluginChatModel(ctx, db, threadID, bot, t.Chat.Tools)
	if err != nil {
		return "", err
	}
	frame := s.pluginChatFrame(threadID, model, bot, t)
	before := ""
	for start := time.Now(); ; {
		if before, _, err = lastAnswer(ctx, db, threadID); err != nil {
			return "", err
		}
		_, sent, busy := s.Threads.StartTurn(threadID, frame)
		if sent {
			break
		}
		if !busy {
			return "", errors.New("the turn could not be started")
		}
		// The owner is writing in this conversation on their own screen.
		if time.Since(start) > pluginTurnCap {
			return "", errors.New("the conversation stayed busy")
		}
		if err := pause(ctx, pluginTurnPoll); err != nil {
			return "", err
		}
	}
	for start := time.Now(); ; {
		if err := pause(ctx, pluginTurnPoll); err != nil {
			return "", err
		}
		if !s.Threads.Busy(threadID) {
			break
		}
		if time.Since(start) > pluginTurnCap {
			return "", errors.New("the turn took over an hour")
		}
	}
	id, text, err := lastAnswer(ctx, db, threadID)
	if err != nil {
		return "", err
	}
	if id == "" || id == before {
		return "", errors.New("the turn ended without an answer; open the conversation in Alma to see why")
	}
	if nooutput.IsSentinel(text) {
		return "", nil
	}
	return text, nil
}

func pause(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func lastAnswer(ctx context.Context, db *sql.DB, threadID string) (id, text string, err error) {
	m, err := chanops.LastAssistant(ctx, db, threadID)
	if err != nil || m == nil {
		return "", "", err
	}
	id, _ = m.Val("id").(string)
	parts, _ := m.Val("parts").([]any)
	return id, pluginchannels.AnswerText(parts), nil
}

// pluginChatModel is the bot's model, else the default one. An agent (ACP)
// brings tools of its own that Alma cannot take away, so a chat without tools
// never runs on one.
func (s *Server) pluginChatModel(ctx context.Context, db *sql.DB, threadID string, bot *bots.BotProfile, tools bool) (string, error) {
	row, ok := readThreadSendRow(ctx, db, threadID)
	if !ok || row == nil {
		return "", errors.New("the conversation is gone: send /new in the chat")
	}
	var tries []string
	if bot != nil && bot.Model != nil && *bot.Model != "" {
		tries = append(tries, qualifyBotModel(ctx, db, *bot.Model))
	}
	if st, err := s.Settings.Stored(ctx); err == nil && st != nil {
		if chat, ok := jsonx.AsObject(st.Val("chat")); ok {
			if def, _ := chat.Val("defaultModel").(string); def != "" {
				tries = append(tries, def)
			}
		}
	}
	if len(tries) == 0 {
		tries = append(tries, "")
	}
	agent := ""
	for _, preferred := range tries {
		model, why := s.automatedTurnModel(ctx, db, threadID, "PluginChannel", preferred, row.model)
		switch {
		case why != "":
			return "", errors.New("no model could be picked: " + why)
		case model == "":
		case !tools && turnModelIsACP(ctx, db, model):
			agent = model
		default:
			return model, nil
		}
	}
	if agent != "" {
		return "", fmt.Errorf("%s is an agent with tools of its own: give this chat's bot another model, or allow tools here", agent)
	}
	return "", errors.New("no model is set up")
}

func (s *Server) pluginChatFrame(threadID, model string, bot *bots.BotProfile, t pluginchannels.Turn) []byte {
	part := jsonx.NewObject()
	part.Set("type", "text")
	part.Set("text", t.Text)
	user := jsonx.NewObject()
	user.Set("role", "user")
	user.Set("parts", []any{part})
	meta := jsonx.NewObject()
	meta.Set("source", pluginchannels.Source)
	data := jsonx.NewObject()
	data.Set("threadId", threadID)
	data.Set("model", model)
	data.Set("userMessage", user)
	data.Set("source", pluginchannels.Source)
	data.Set("userMessageMetadata", meta)
	name, soul := "", ""
	if bot != nil {
		if bot.ReasoningEffort != nil && *bot.ReasoningEffort != "" {
			data.Set("reasoningEffort", *bot.ReasoningEffort)
		}
		if t.Chat.Guest() {
			name, soul = bot.Name, s.Bots.Registry.ReadSoul(bot)
		} else {
			data.Set("botId", bot.ID)
		}
	}
	if !t.Chat.Tools {
		data.Set("noTools", true)
	}
	data.Set("ephemeralContext", pluginchannels.Guide(t, name, soul))
	frame := jsonx.NewObject()
	frame.Set("type", "generate_response")
	frame.Set("data", data)
	return jsonx.Marshal(frame)
}
