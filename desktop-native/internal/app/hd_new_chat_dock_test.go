package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// ncDock is the herdr page with its dock, taken through a new chat's first
// message by the code that does it (hdsCreate): what each frame does to the
// route and the dock, without drawing.
type ncDock struct {
	t  *testing.T
	a  *App
	s  *artState
	ch chan func()
}

// The folders' workspaces are named after them: /repo/alma is ws-alma.
func newNcDock(t *testing.T) *ncDock {
	t.Helper()
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/workspaces/resolve-path" {
			var body struct {
				Path string `json:"path"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "ws-" + filepath.Base(body.Path), "path": body.Path})
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	a := New()
	t.Cleanup(a.Close)
	d := &ncDock{t: t, a: a, ch: make(chan func(), 256)}
	a.post = func(fn func()) { d.ch <- fn }
	a.client = api.NewClient(srv.URL)
	a.settingsTree = map[string]any{}
	reg := herdr.NewRegistry("http://127.0.0.1:1", nil, nil)
	reg.Refresh()
	t.Cleanup(reg.Close)
	a.hds.reg, a.hds.watched = reg, map[string]bool{}
	a.current, a.cv.page = "", "/agents"
	d.s = a.artSFor(true)
	t.Cleanup(func() { artStatesMu.Lock(); delete(artHdStates, a); artStatesMu.Unlock() })
	return d
}

// frame is a frame of the page and its dock, then the answers it asked for.
func (d *ncDock) frame() {
	d.t.Helper()
	step := func() {
		d.a.hdsFollowRoute()
		d.a.artThreadSwitch()
	}
	step()
	quiet := 0
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
		select {
		case fn := <-d.ch:
			fn()
			step()
			quiet = 0
		case <-time.After(5 * time.Millisecond):
			if quiet++; !d.s.binding && quiet > 4 {
				return
			}
		}
	}
	d.t.Fatal("the dock never settled")
}

// chat goes to a chat already open, in a folder.
func (d *ncDock) chat(id, cwd string) {
	d.t.Helper()
	h := &d.a.hds
	h.fresh, h.freshHost, h.freshUntil = herdr.Pane{ID: id, Cwd: cwd}, herdr.LocalHostID, time.Now().Add(time.Minute)
	d.a.navigate(herdr.PaneRoute(herdr.LocalHostID, id))
	d.frame()
	if got := d.a.artOwner(); got != "hd:"+herdr.LocalHostID+":"+id {
		d.t.Fatalf("on %q, want chat %s", got, id)
	}
}

// newChat goes to the new-chat page of a folder: no pane, so no dock.
func (d *ncDock) newChat(cwd, pane string) *hdsCreating {
	d.t.Helper()
	cr := &hdsCreating{id: hdsCreatingID(), host: herdr.LocalHostID, store: d.a.hds.reg.Store(herdr.LocalHostID),
		ws: herdr.Workspace{ID: "w1"}, cwd: cwd, lazy: true, pane: pane}
	d.a.hds.creating = cr
	d.a.navigate(herdr.PaneRoute(cr.host, cr.id))
	d.frame()
	if got := d.a.artOwner(); got != "" {
		d.t.Fatalf("the new-chat page's dock belongs to %q", got)
	}
	return cr
}

// started waits until the first message is through and the chat is there.
func (d *ncDock) started(cr *hdsCreating) {
	d.t.Helper()
	for end := time.Now().Add(5 * time.Second); cr.busy; {
		select {
		case fn := <-d.ch:
			fn()
		case <-time.After(5 * time.Millisecond):
			if time.Now().After(end) {
				d.t.Fatal("the chat never started")
			}
		}
	}
	d.frame()
}

func (d *ncDock) want(what string, open bool, tab string) {
	d.t.Helper()
	if d.s.open != open || open && d.s.tab != tab {
		d.t.Fatalf("%s: dock open=%v on %q, want open=%v on %q", what, d.s.open, d.s.tab, open, tab)
	}
}

// A first message never brings the Terminal up beside the chat it starts.
// The dock is left open on the Terminal in another chat, and the new-chat
// page, which has no dock, is between the two.
func TestNewChatNeverOpensOnTheTerminal(t *testing.T) {
	const alma, magpie = "/repo/alma", "/repo/magpie"
	left := func(t *testing.T, tab string) *ncDock {
		d := newNcDock(t)
		d.chat("old", alma)
		d.a.artOpen(tab)
		d.frame()
		d.want("the chat before", true, tab)
		return d
	}

	t.Run("waited for on its page", func(t *testing.T) {
		d := left(t, artTabTerminal)
		cr := d.newChat(alma, "new")
		d.a.hdsCreate(cr, false)
		d.started(cr)
		d.want("the new chat", false, "")
	})

	// 2026-12-27: sent, a look at another project's chat while the agent
	// started, and back.
	t.Run("another chat looked at meanwhile", func(t *testing.T) {
		d := left(t, artTabTerminal)
		artSaveTab("ws-magpie", artTabTerminal)
		cr := d.newChat(alma, "new")
		d.chat("other", magpie)
		d.want("the other chat, as it was left", true, artTabTerminal)
		d.a.hdsCreate(cr, false)
		d.started(cr)
		d.want("the other chat, still on screen", true, artTabTerminal)
		d.a.navigate(herdr.PaneRoute(herdr.LocalHostID, "new"))
		d.frame()
		d.want("the new chat", false, "")
	})

	// An Alma chat has a dock of its own, which this is none of.
	t.Run("an Alma chat looked at meanwhile", func(t *testing.T) {
		d := left(t, artTabTerminal)
		cr := d.newChat(alma, "new")
		d.a.current = "t1"
		own := d.a.artS()
		own.open, own.tab, own.lastCurrent = true, artTabTerminal, "t1"
		d.a.hdsCreate(cr, false)
		for end := time.Now().Add(5 * time.Second); cr.busy && time.Now().Before(end); {
			select {
			case fn := <-d.ch:
				fn()
			case <-time.After(5 * time.Millisecond):
			}
		}
		if !own.open {
			t.Fatal("the Alma chat's dock closed")
		}
		d.a.current = ""
		d.a.navigate(herdr.PaneRoute(herdr.LocalHostID, "new"))
		d.frame()
		d.want("the new chat", false, "")
	})

	// A tab picked before the folder's workspace is in is not closed, nor
	// changed for the Terminal, when it lands.
	t.Run("a tab picked at once", func(t *testing.T) {
		d := left(t, artTabFiles)
		artSaveTab("ws-magpie", artTabTerminal)
		cr := d.newChat(magpie, "new")
		d.a.artHdGuardNewChat("hd:"+cr.host+":new", true)
		h := &d.a.hds
		h.creating = nil
		h.fresh, h.freshHost, h.freshUntil = herdr.Pane{ID: "new", Cwd: magpie}, cr.host, time.Now().Add(time.Minute)
		d.a.navigate(herdr.PaneRoute(cr.host, "new"))
		d.a.hdsFollowRoute()
		d.a.artThreadSwitch()
		d.a.artSetTab(artTabCommit)
		d.frame()
		if d.s.wsID != "ws-magpie" {
			t.Fatalf("bound to %q, want ws-magpie", d.s.wsID)
		}
		d.want("the new chat", true, artTabCommit)
	})

	// The agent goes on in another folder (a worktree) after the first bind:
	// that folder's remembered Terminal is no more asked for than the
	// first's, and the tab being read stays.
	t.Run("its folder moves", func(t *testing.T) {
		d := left(t, artTabFiles)
		artSaveTab("ws-magpie", artTabFiles)
		artSaveTab("ws-tree", artTabTerminal)
		cr := d.newChat(magpie, "new")
		d.a.hdsCreate(cr, false)
		d.started(cr)
		d.want("the new chat", true, artTabFiles)
		owner := d.a.artOwner()
		d.s.hdWantOwner, d.s.hdWant = owner, "/repo/tree"
		d.a.artHdBind(owner)
		d.frame()
		if d.s.wsID != "ws-tree" {
			t.Fatalf("bound to %q, want ws-tree", d.s.wsID)
		}
		d.want("the new chat, gone on in a worktree", true, artTabFiles)
	})
}

// The Terminal asked for in a new chat stays, and a chat that is no longer
// new takes the dock as it was left, like any other.
func TestNewChatKeepsTheTerminalAskedFor(t *testing.T) {
	const alma, magpie = "/repo/alma", "/repo/magpie"
	d := newNcDock(t)
	artSaveTab("ws-tree", artTabTerminal)
	cr := d.newChat(alma, "new")
	d.a.hdsCreate(cr, false)
	d.started(cr)
	d.want("the new chat", false, "")

	d.a.artOpen(artTabTerminal)
	d.frame()
	d.want("Terminal opened by hand", true, artTabTerminal)
	owner := d.a.artOwner()
	d.s.hdWantOwner, d.s.hdWant = owner, "/repo/tree"
	d.a.artHdBind(owner)
	d.frame()
	d.want("its folder moved", true, artTabTerminal)

	// Another new chat, seen and left with its dock closed; the Terminal
	// opened in a second chat is there on coming back.
	cr = d.newChat(alma, "newer")
	d.a.hdsCreate(cr, false)
	d.started(cr)
	d.want("the newer chat", false, "")
	d.chat("other", magpie)
	d.a.artOpen(artTabTerminal)
	d.frame()
	d.chat("newer", alma)
	d.want("back in the newer chat", true, artTabTerminal)
}
