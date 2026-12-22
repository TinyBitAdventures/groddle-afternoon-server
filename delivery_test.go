package main

// Guards for root R3 (2026-12-06): every message kind the server sends says how it reaches the player
// (delivery.go), and every owed kind survives a disconnect, a replaced socket and a reconnect.

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// deliveryDynamic: functions that build a message whose "t" is a parameter, and every kind their
// callers pass. A new kind passed to one, or a new such function, fails until it is named here (and
// in deliveries).
var deliveryDynamic = map[string][]string{
	"balls.go frame":      {"ball_state", "ball_kicked"},
	"buddies.go presence": {"buddy_online", "buddy_offline", "buddy_moved"},
	"crowns.go stateJSON": {"crown_go", "crown_state", "crown_tag", "crown_lock"},
	"mayhem.go stateJSON": {"mayhem_go", "mayhem_bump", "mayhem_state"},
	"quarter.go answer":   {"quarter_claimed", "quarter_moved", "quarter_released"},
}

// deliveryOwedDynamic: functions that owe a kind held in a variable, and the kinds they owe.
var deliveryOwedDynamic = map[string][]string{
	"quarter.go settle": {"quarter_claimed", "quarter_moved", "quarter_released"},
}

type sentKind struct {
	plain map[string][]string // kind -> where it is built as {"t": kind}
	owed  map[string][]string // kind -> where it is owed (OweLocked)
	dyn   map[string]int      // "file func" -> the parameter index that names "t"
	calls map[string][]string // "file func" -> string literals passed at that index
	owedV map[string]bool     // "file func" owing a kind held in a variable
}

// sentKinds reads every non-test Go file of the server.
func sentKinds(t *testing.T) sentKind {
	t.Helper()
	out := sentKind{plain: map[string][]string{}, owed: map[string][]string{}, dyn: map[string]int{}, calls: map[string][]string{}, owedV: map[string]bool{}}
	files, _ := filepath.Glob("*.go")
	fset := token.NewFileSet()
	parsed := map[string]*ast.File{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed[f] = file
	}
	// First: the literal kinds, OweLocked's kinds, and the functions whose "t" is a parameter.
	for f, file := range parsed {
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			params := map[string]int{}
			i := 0
			for _, field := range fn.Type.Params.List {
				for _, n := range field.Names {
					params[n.Name] = i
					i++
				}
				if len(field.Names) == 0 {
					i++
				}
			}
			key := f + " " + fn.Name.Name
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.KeyValueExpr:
					k, ok := x.Key.(*ast.BasicLit)
					if !ok || k.Kind != token.STRING || k.Value != `"t"` {
						return true
					}
					switch v := x.Value.(type) {
					case *ast.BasicLit:
						if v.Kind == token.STRING {
							kind, _ := strconv.Unquote(v.Value)
							out.plain[kind] = append(out.plain[kind], fset.Position(x.Pos()).String())
						}
					case *ast.Ident:
						if idx, ok := params[v.Name]; ok {
							out.dyn[key] = idx
						} else {
							out.dyn[key] = -1 // a local: name the function and its kinds by hand
						}
					default:
						out.dyn[key] = -1
					}
				case *ast.CallExpr:
					if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "OweLocked" && len(x.Args) >= 2 {
						if v, ok := x.Args[1].(*ast.BasicLit); ok && v.Kind == token.STRING {
							kind, _ := strconv.Unquote(v.Value)
							out.owed[kind] = append(out.owed[kind], fset.Position(x.Pos()).String())
						} else {
							out.owedV[key] = true
						}
					}
				}
				return true
			})
		}
	}
	// Then: what the callers of those functions pass where "t" is.
	for f, file := range parsed {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			name := ""
			switch fn := call.Fun.(type) {
			case *ast.SelectorExpr:
				name = fn.Sel.Name
			case *ast.Ident:
				name = fn.Name
			}
			key := f + " " + name
			idx, ok := out.dyn[key]
			if !ok || idx < 0 || idx >= len(call.Args) {
				return true
			}
			if v, ok := call.Args[idx].(*ast.BasicLit); ok && v.Kind == token.STRING {
				kind, _ := strconv.Unquote(v.Value)
				out.calls[key] = append(out.calls[key], kind)
			}
			return true
		})
	}
	return out
}

// A message kind with no declared delivery fails here: say how it reaches the player (delivery.go).
func TestDeliveryEveryKindDeclared(t *testing.T) {
	s := sentKinds(t)
	need := map[string]string{}
	for kind, at := range s.plain {
		need[kind] = at[0]
	}
	for kind, at := range s.owed {
		need[kind] = at[0]
	}
	for key, idx := range s.dyn {
		kinds, ok := deliveryDynamic[key]
		if !ok {
			t.Errorf("%s builds a message whose \"t\" is not a literal (param %d): name it and its kinds in deliveryDynamic", key, idx)
			continue
		}
		for _, k := range kinds {
			need[k] = key
		}
		for _, k := range s.calls[key] {
			if !slices.Contains(kinds, k) {
				t.Errorf("%s is called with %q, not in deliveryDynamic", key, k)
			}
		}
	}
	for key := range deliveryDynamic {
		if _, ok := s.dyn[key]; !ok {
			t.Errorf("deliveryDynamic names %s, which builds no message with a non-literal \"t\"", key)
		}
	}
	for key := range s.owedV {
		kinds, ok := deliveryOwedDynamic[key]
		if !ok {
			t.Errorf("%s owes a kind held in a variable: name it and its kinds in deliveryOwedDynamic", key)
			continue
		}
		for _, k := range kinds {
			need[k] = key
			s.owed[k] = append(s.owed[k], key)
		}
	}
	var missing []string
	for kind, at := range need {
		d, ok := deliveries[kind]
		switch {
		case !ok:
			missing = append(missing, kind+" ("+at+")")
		case strings.TrimSpace(d.why) == "":
			t.Errorf("%s: a delivery needs a reason", kind)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("message kinds with no declared delivery (delivery.go: owed, acked, site, answer, street, game or moment, with why):\n  %s", strings.Join(missing, "\n  "))
	}
	for kind := range deliveries {
		if _, ok := need[kind]; !ok {
			t.Errorf("delivery.go names %q, which nothing sends any more", kind)
		}
	}
	// Owed means owed: OweLocked only for kinds declared owed, and an owed kind built plain says why.
	for kind, at := range s.owed {
		if d := deliveries[kind]; d.how != deliverOwed {
			t.Errorf("%s is owed (%s) but declared otherwise in delivery.go", kind, at[0])
		}
	}
	for kind, d := range deliveries {
		if d.how != deliverOwed {
			continue
		}
		if _, ok := s.owed[kind]; !ok {
			t.Errorf("%s is declared owed, but nothing owes it (h.OweLocked)", kind)
		}
		plainToo := len(s.plain[kind]) > 0
		for key, kinds := range deliveryDynamic {
			if slices.Contains(kinds, kind) && !slices.Contains(deliveryOwedDynamic[strings.Replace(key, " answer", " settle", 1)], kind) {
				plainToo = true
			}
		}
		if plainToo && strings.TrimSpace(d.plain) == "" {
			t.Errorf("%s is owed but also sent plain (%v): owe it everywhere, or say in delivery.go's plain why the plain one may be lost", kind, s.plain[kind])
		}
	}
}

// Every owed kind, through the hub: online at once, again on a reconnect after a disconnect, to the
// socket that replaced the old one, again on a street join after oweResendAfter while not acked, never
// after the ack, and never twice in one connect.
func TestOwedKindsSurviveDisconnectReplaceAndReconnect(t *testing.T) {
	var kinds []string
	for kind, d := range deliveries {
		if d.how == deliverOwed {
			kinds = append(kinds, kind)
		}
	}
	sort.Strings(kinds)
	if len(kinds) == 0 {
		t.Fatal("no owed kinds")
	}
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) {
			now := time.Unix(1_800_000_000, 0)
			saved := modules
			modules = nil
			h := NewHub(func() time.Time { return now })
			modules = saved
			count := func(cl *Client, oid string) int {
				n := 0
				for _, m := range drain(cl) {
					if m["t"] == kind && m["oid"] == oid {
						n++
					}
				}
				return n
			}
			join := func(cl *Client) { send(h, cl, map[string]any{"t": "join", "street": "GA5", "x": 0, "y": 0}) }

			// Online: sent at once, once.
			a := h.Connect(Claims{Sub: 7, Name: "Ada"})
			join(a)
			drain(a)
			h.mu.Lock()
			oid := h.OweLocked(7, kind, "t-1", map[string]any{"n": 1})
			h.mu.Unlock()
			if oid != kind+":t-1" {
				t.Fatalf("oid %q", oid)
			}
			if n := count(a, oid); n != 1 {
				t.Fatalf("online: %d sends", n)
			}

			// Disconnect, then reconnect and join: once on the connect, not again on the join at once.
			h.Disconnect(a)
			b := h.Connect(Claims{Sub: 7, Name: "Ada"})
			join(b)
			if n := count(b, oid); n != 1 {
				t.Fatalf("reconnect and join: %d sends", n)
			}

			// A second browser replaces the socket: the new one gets it.
			c := h.Connect(Claims{Sub: 7, Name: "Ada"})
			if n := count(b, oid); n != 0 {
				t.Fatalf("the replaced socket was sent it %d times", n)
			}
			join(c)
			if n := count(c, oid); n != 1 {
				t.Fatalf("replace: %d sends to the new socket", n)
			}

			// Still not acked: a join after oweResendAfter sends it again (a page that was not listening).
			now = now.Add(oweResendAfter)
			join(c)
			if n := count(c, oid); n != 1 {
				t.Fatalf("join after %v unacked: %d sends", oweResendAfter, n)
			}

			// Owed while offline: kept for the next connect.
			h.Disconnect(c)
			h.mu.Lock()
			oid2 := h.OweLocked(7, kind, "t-2", map[string]any{"n": 2})
			h.mu.Unlock()
			d := h.Connect(Claims{Sub: 7, Name: "Ada"})
			msgs := drain(d)
			got := map[string]int{}
			for _, m := range msgs {
				if m["t"] == kind {
					got[m["oid"].(string)]++
				}
			}
			if got[oid] != 1 || got[oid2] != 1 {
				t.Fatalf("offline then connect: %v", got)
			}

			// Acked: never again.
			send(h, d, map[string]any{"t": "owed_ack", "id": oid})
			send(h, d, map[string]any{"t": "owed_ack", "id": oid2})
			h.Disconnect(d)
			e := h.Connect(Claims{Sub: 7, Name: "Ada"})
			join(e)
			now = now.Add(time.Minute)
			join(e)
			for _, m := range drain(e) {
				if m["t"] == kind {
					t.Fatalf("acked, still sent: %v", m)
				}
			}
			h.mu.Lock()
			left := h.OwedLocked(7)
			h.mu.Unlock()
			if len(left) != 0 {
				t.Fatalf("still owed: %v", left)
			}
		})
	}
}

// The book keeps across a restart (-owed-file), forgets what is older than oweKeep, and refuses ids
// that are not oids.
func TestOwedBookFileAndKeep(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owed.json")
	was := oweFileForTest
	oweFileForTest = path
	defer func() { oweFileForTest = was }()
	now := time.Unix(1_800_000_000, 0)
	saved := modules
	modules = nil
	h := NewHub(func() time.Time { return now })
	h.mu.Lock()
	h.OweLocked(7, "radiate_done", "7-1", map[string]any{"rad": "7-1"})
	if h.OweLocked(7, "radiate_done", "bad id!", map[string]any{}) != "" {
		t.Fatal("a bad id was owed")
	}
	h.mu.Unlock()
	flushStateWrites(path)

	h2 := NewHub(func() time.Time { return now.Add(time.Hour) })
	modules = saved
	h2.mu.Lock()
	got := h2.OwedLocked(7)
	h2.mu.Unlock()
	if len(got) != 1 || got[0] != "radiate_done:7-1" {
		t.Fatalf("after a restart: %v", got)
	}
	cl := h2.Connect(Claims{Sub: 7, Name: "Ada"})
	var heard map[string]any
	for _, m := range drain(cl) {
		if m["t"] == "radiate_done" {
			heard = m
		}
	}
	if heard == nil || heard["rad"] != "7-1" {
		t.Fatalf("not sent after a restart: %v", heard)
	}
	b, _ := json.Marshal(heard)
	if !strings.Contains(string(b), `"oid":"radiate_done:7-1"`) {
		t.Fatalf("no oid: %s", b)
	}

	modules = nil
	h3 := NewHub(func() time.Time { return now.Add(oweKeep + time.Hour) })
	modules = saved
	h3.mu.Lock()
	defer h3.mu.Unlock()
	if left := h3.owe.items(7); len(left) != 0 {
		t.Fatalf("older than oweKeep, still owed: %v", left)
	}
}
