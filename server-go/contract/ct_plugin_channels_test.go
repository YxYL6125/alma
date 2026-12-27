//go:build contract

package contract

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// A plugin that carries a network's chats (#382). `say` hands a message over
// and answers what became of it, `sent` is what Alma gave it to send.
const ctChannelPlugin = `export async function activate(context) {
  const sent = [];
  const channel = context.channels.register({ id: 'qq', name: 'CT QQ', send: async m => { sent.push(m); } });
  const ds = [
    context.commands.register('say', async m => channel.receive(m)),
    context.commands.register('sent', async () => sent),
  ];
  return { dispose() { ds.forEach(d => d.dispose()); channel.dispose(); } };
}
`

// Nobody is answered before the user allows the chat; then a group's message
// that names the bot is answered through the plugin, once, by a turn without
// tools in a conversation of its own.
func TestCtPluginChannels(t *testing.T) {
	if ctServer() != "go" {
		t.Skip("the Go server answers a plugin's chats")
	}
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	id := ctPluginID("ct-chan")
	ctInstallPlugin(t, c, id, map[string]any{"permissions": []any{"channels:register"}}, ctChannelPlugin)
	channel := "plugin:" + id + ":qq"
	run := func(cmd string, args ...any) any {
		t.Helper()
		return c.post("/api/plugins/execute-command", map[string]any{"commandId": id + "." + cmd, "args": args}).Want(200).Obj()["result"]
	}
	say := func(mid, chat, text string, mentioned bool) string {
		t.Helper()
		return str(run("say", map[string]any{"id": mid, "account": "10001", "chatId": chat, "chatName": "Team " + chat, "kind": "group",
			"sender": map[string]any{"id": 7, "name": "Ann"}, "text": text, "mentioned": mentioned}))
	}
	find := func() map[string]any {
		list, _ := c.get("/api/plugin-channels").Want(200).Obj()["channels"].([]any)
		for _, v := range list {
			if m, ok := v.(map[string]any); ok && m["key"] == channel {
				return m
			}
		}
		return nil
	}
	if got := say("m1", "42", "is anyone there?", true); got != "waiting" {
		t.Fatalf("a chat nobody allowed: %q", got)
	}
	st := find()
	if st == nil || st["name"] != "CT QQ" {
		t.Fatalf("status: %v", st)
	}
	waiting, _ := st["waiting"].([]any)
	if len(waiting) != 1 || dig(waiting[0], "chat") != "10001/42" || dig(waiting[0], "name") != "Team 42" {
		t.Fatalf("waiting: %v", waiting)
	}
	if n := len(llm.RequestsOf(mockllm.KindChat)); n != 0 {
		t.Fatalf("%d model calls for a chat nobody allowed", n)
	}

	c.put("/api/settings", map[string]any{"chat": map[string]any{"defaultModel": model}, "pluginChannels": map[string]any{"chats": []any{
		map[string]any{"channel": channel, "chat": "10001/42", "name": "Team 42", "kind": "group", "answer": "mention"},
	}}}).Want(200)
	t.Cleanup(func() { c.put("/api/settings", map[string]any{"pluginChannels": map[string]any{"chats": []any{}}}) })
	llm.SetDefault(mockllm.Reply{Text: "Hello from Alma."})
	if got := say("m2", "42", "just talking", false); got != "ignored" {
		t.Fatalf("a message that names nobody: %q", got)
	}
	if got := say("m3", "42", "what is the plan?", true); got != "queued" {
		t.Fatalf("an allowed chat: %q", got)
	}
	var sent []any
	eventually(t, 90*time.Second, "the answer reaches the plugin", func() bool {
		sent, _ = run("sent").([]any)
		return len(sent) > 0
	})
	b, _ := json.Marshal(sent)
	if len(sent) != 1 || dig(sent[0], "text") != "Hello from Alma." || dig(sent[0], "chatId") != "42" || dig(sent[0], "account") != "10001" ||
		dig(sent[0], "kind") != "group" || dig(sent[0], "replyTo") != "m3" {
		t.Fatalf("sent: %s; status %v", b, find())
	}
	if got := say("m3", "42", "what is the plan?", true); got != "duplicate" {
		t.Fatalf("the same message again: %q", got)
	}
	var turn *mockllm.Request
	for _, r := range llm.RequestsOf(mockllm.KindChat) {
		if strings.Contains(string(r.Body), "what is the plan?") && strings.Contains(string(r.Body), "channel_context") {
			turn = &r
			break
		}
	}
	if turn == nil {
		t.Fatal("no model call carries the message and where it came from")
	}
	if tools, _ := turn.JSON["tools"].([]any); len(tools) != 0 {
		t.Fatalf("a chat without tools got %d", len(tools))
	}

	c.post("/api/plugins/"+esc(id)+"/disable", nil).Want(200)
	eventually(t, 10*time.Second, "a plugin that is off has no channel", func() bool { return find() == nil })
}
