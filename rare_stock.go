package main

// The Extremely Rare Items Vendor's limited stock (Austin 2026-12-09): 99 Imitation Grichmas Yetis
// for the whole world.
//
// Glitch: catalog_stores.js store 25, "Extremely Rare Items Vendor" (1603-1631), sold
// {class_tsid: "limited_edition_imitation_grichmas_yeti", cost: 3000000, total_quantity: 99},
// with no season gate (the yeti came in 2012-11, the vendors were set down by hand). The count was
// players/inc_stores.js's: storeAdjustInventory (568-582) read store_sold[class] off the vendor
// instance, getStoreItems (520-541) sold at most total_quantity - store_sold ("This store no
// longer sells that item." at none, storeBuy 130-133), and storeBuy (208-214) added what was
// bought after the charge. Glitch kept it on each vendor; the remake has one vendor for the world
// (rare_vendor.go, and the penalty cell's Smuggler shows the same stock), so the count is the
// world's, kept here. The game's js/rare-stock.js holds the same rows; solo counts its own 99.
//
// A take holds its units at once, under the hub lock, so two buyers can never both get the 99th;
// the ledger is then asked (off the lock) whether the buyer holds the price (at its best haggled 90%) (ledger/has with
// "currants", groddle-afternoon-site src/LedgerUse.php), so a page cannot empty the stock without
// the currants to pay. Yes: the sale is counted and written to the state file (synced) before the
// page is told, and the page then buys as from any vendor (the save shows the yeti and the
// currants gone; the ledger checks that as any vendor buy). No, or no answer: the units go back.
// Without the site's ledger (-trade-ledger off, tests) the page's word is taken.
//
// Protocol:
//   client -> server  {"t":"rare_stock_sync"}
//   server -> client  {"t":"rare_stock","stock":{"<class>":{"left":12,"total":99}}}
//                     the answer to a sync, and to everyone on the vendor's street after a sale
//   client -> server  {"t":"rare_stock_take","c":"<class>","n":1,"req":"<page id>"}
//   server -> client  {"t":"rare_stock_took","req":…,"c":…,"ok":true,"n":1,"left":11,"total":99}
//                     | {"t":"rare_stock_took","req":…,"c":…,"ok":false,"text":"…","left":…,"total":99}

import (
	"encoding/json"
	"flag"
	"log"
	"sort"
	"testing"
)

// rareStockRow is one counted row of store 25: how many the world gets, at what price.
type rareStockRow struct {
	total int
	cost  int64
}

// rareStockRows: catalog_stores.js 1628-1631. Store 25's other counted rows (the Antique Spigot
// 331, the Rube Shaped Potato 247, the Factory Defect Chick 171) are sold uncounted, as before.
var rareStockRows = map[string]rareStockRow{
	"limited_edition_imitation_grichmas_yeti": {total: 99, cost: 3000000},
}

const (
	rareStockTextGone  = "This store no longer sells that item."           // inc_stores.js storeBuy 132
	rareStockTextBroke = "Sorry, you can't afford that."                   // inc_stores.js storeBuy 159
	rareStockTextZero  = "You can't buy a negative/zero amount of things!" // inc_stores.js storeBuy 117
	rareStockTextSlow  = "Slow down a little."
	rareStockTextBank  = "The vendor can't check your currants just now. Try again in a moment."
	rareStockReqMax    = 40
	// rareStockBestHaggle: the percent of the price the best haggling pays.
	rareStockBestHaggle = 90
)

var rareStockFileFlag = flag.String("rare-stock-file", "", "file that keeps how many of the Extremely Rare Items Vendor's limited rows the world has bought (default: realtime-rare-stock.json beside -secret-file; off: memory only)")

// rareStockFileForTest lets a test give the module a state file; under go test the flag is ignored.
var rareStockFileForTest string

// rareStockLedger answers whether a player's ledger holds at least that many currants.
type rareStockLedger interface {
	affords(id int64, currants int64) (ok, answered bool)
}

func (l *httpLedger) affords(id int64, currants int64) (ok, answered bool) {
	a := l.call(ledgerRouteHas, map[string]any{"id": id, "c": []string{}, "currants": currants})
	if a.Status != "settled" || a.Currants == nil {
		return false, false
	}
	return *a.Currants, true
}

// rareSale is one sale, kept for the record.
type rareSale struct {
	C  string `json:"c"`
	ID int64  `json:"id"`
	N  int    `json:"n"`
	At int64  `json:"at"` // Unix seconds
}

type rareStockFile struct {
	V     int            `json:"v"`
	Sold  map[string]int `json:"sold"`
	Sales []rareSale     `json:"sales"`
}

type rareCommit struct {
	cl    *Client
	id    int64
	class string
	req   string
	total int
	n     int
	at    int64
}

type rareStock struct {
	h          *Hub
	sold       map[string]int // every class ever counted, kept even when no row names it any more
	sales      []rareSale
	held       map[string]int // units held for takes waiting on the ledger or disk save
	asking     map[int64]bool // a player's take waiting on the ledger or disk save
	commits    []rareCommit   // serialized off-lock synced saves
	committing bool
	ledger     rareStockLedger
	spawn      func(func()) // runs a ledger/disk call off the hub lock (tests run it in place)
	path       string
}

func init() { modules = append(modules, newRareStock) }

func newRareStock(h *Hub) Module {
	m := &rareStock{h: h, sold: map[string]int{}, held: map[string]int{}, asking: map[int64]bool{}, spawn: func(fn func()) { go fn() }}
	if m.path = statePath(rareStockFileForTest, rareStockFileFlag, "realtime-rare-stock.json"); m.path != "" {
		if err := m.load(); err != nil {
			log.Printf("rare stock %s: %v (kept in memory only)", m.path, err)
			m.path = ""
		}
	}
	if !testing.Testing() {
		if site, _ := newLedgerFromFlags(); site != nil {
			if l, ok := site.(*httpLedger); ok {
				m.ledger = l
				log.Printf("rare stock: takes asked of the ledger at %s", l.base)
			}
		}
	}
	return m
}

func (m *rareStock) Register(r *Registry) {
	r.Handle("rare_stock_sync", func(cl *Client, _ json.RawMessage) { m.h.SendLocked(cl, m.frame()) })
	r.Handle("rare_stock_take", m.take)
	r.OnDisconnect(func(cl *Client) { delete(m.asking, cl.ID()) })
	r.OnShutdown(func() { m.save() })
	// For tests: how many of a class are left.
	r.Provide("rareStock.left", func(c string) int { return m.left(c) })
}

// left is how many of a counted class the world can still buy (holds count as gone).
func (m *rareStock) left(c string) int {
	row, ok := rareStockRows[c]
	if !ok {
		return 0
	}
	return max(0, row.total-m.sold[c]-m.held[c])
}

func (m *rareStock) frame() map[string]any {
	stock := map[string]any{}
	for c, row := range rareStockRows {
		stock[c] = map[string]any{"left": m.left(c), "total": row.total}
	}
	return map[string]any{"t": "rare_stock", "stock": stock}
}

func (m *rareStock) take(cl *Client, frame json.RawMessage) {
	var msg struct {
		C   string `json:"c"`
		N   int    `json:"n"`
		Req string `json:"req"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	if len(msg.Req) > rareStockReqMax {
		msg.Req = msg.Req[:rareStockReqMax]
	}
	row, counted := rareStockRows[msg.C]
	answer := func(ok bool, n int, text string) {
		out := map[string]any{"t": "rare_stock_took", "req": msg.Req, "c": msg.C, "ok": ok, "left": m.left(msg.C), "total": row.total}
		if ok {
			out["n"] = n
		} else {
			out["text"] = text
		}
		m.h.SendLocked(cl, out)
	}
	switch {
	case !counted:
		answer(false, 0, rareStockTextGone)
		return
	case msg.N < 1:
		answer(false, 0, rareStockTextZero)
		return
	case m.asking[cl.ID()]:
		answer(false, 0, rareStockTextSlow)
		return
	}
	n := min(msg.N, m.left(msg.C)) // getStoreItems: no more than are left
	if n < 1 {
		answer(false, 0, rareStockTextGone)
		return
	}
	id := cl.ID()
	m.held[msg.C] += n
	m.asking[id] = true
	settle := func(ok, answered bool) {
		switch {
		case !answered:
			m.held[msg.C] -= n
			delete(m.asking, id)
			answer(false, 0, rareStockTextBank)
			return
		case !ok:
			m.held[msg.C] -= n
			delete(m.asking, id)
			answer(false, 0, rareStockTextBroke)
			return
		}
		m.commits = append(m.commits, rareCommit{cl: cl, id: id, class: msg.C, req: msg.Req, total: row.total, n: n, at: m.h.Now().Unix()})
		if !m.committing {
			m.commitNext()
		}
	}
	if m.ledger == nil {
		settle(true, true)
		return
	}
	// The least the page may charge: the best haggled price (the Harry the Haggler cards take up to
	// 10% off, the game's js/vendor.js vendorBuyUnitPrice; its tools/build-economy.mjs BEST_HAGGLE).
	cost := row.cost * rareStockBestHaggle / 100 * int64(n)
	m.spawn(func() {
		ok, answered := m.ledger.affords(id, cost)
		m.h.After(0, func() { settle(ok, answered) })
	})
}

func (m *rareStock) commitNext() {
	for len(m.commits) > 0 {
		c := m.commits[0]
		m.commits = m.commits[1:]
		sale := rareSale{C: c.class, ID: c.id, N: c.n, At: c.at}
		finish := func(err error) {
			m.held[c.class] -= c.n
			delete(m.asking, c.id)
			if err != nil {
				log.Printf("rare stock %s: %v", m.path, err)
				m.h.SendLocked(c.cl, map[string]any{"t": "rare_stock_took", "req": c.req, "c": c.class, "ok": false, "text": rareStockTextBank, "left": m.left(c.class), "total": c.total})
				return
			}
			m.sold[c.class] += c.n
			m.sales = append(m.sales, sale)
			log.Printf("rare stock: %d bought %d %s, %d left", c.id, c.n, c.class, m.left(c.class))
			m.h.SendLocked(c.cl, map[string]any{"t": "rare_stock_took", "req": c.req, "c": c.class, "ok": true, "n": c.n, "left": m.left(c.class), "total": c.total})
			m.h.BroadcastStreetLocked(rareVendorStreet, m.frame(), 0)
		}
		if m.path == "" {
			finish(nil)
			continue
		}
		sold := make(map[string]int, len(m.sold)+1)
		for k, v := range m.sold {
			sold[k] = v
		}
		sold[c.class] += c.n
		sales := make([]rareSale, len(m.sales)+1)
		copy(sales, m.sales)
		sales[len(m.sales)] = sale
		sort.SliceStable(sales, func(i, j int) bool { return sales[i].At < sales[j].At })
		b, err := json.Marshal(rareStockFile{V: 1, Sold: sold, Sales: sales})
		if err != nil {
			finish(err)
			continue
		}
		path := m.path
		m.committing = true
		m.spawn(func() {
			flushStateWrites(path)
			werr := writeFileSynced(path, b)
			m.h.After(0, func() {
				m.committing = false
				finish(werr)
				if !m.committing && len(m.commits) > 0 {
					m.commitNext()
				}
			})
		})
		return
	}
}

func (m *rareStock) load() error {
	var f rareStockFile
	ok, err := readStateFile("rare stock", m.path, &f)
	if err != nil || !ok {
		return err
	}
	// Every row is kept, a class no row names any more too, so a later save never drops a count.
	for c, n := range f.Sold {
		if n > 0 {
			m.sold[c] = n
		}
	}
	m.sales = f.Sales
	log.Printf("rare stock %s: sold %v", m.path, m.sold)
	return nil
}

// save writes the whole state now, synced (a sale is on disk before the buyer hears of it).
func (m *rareStock) save() bool {
	if m.path == "" {
		return true
	}
	f := rareStockFile{V: 1, Sold: m.sold, Sales: m.sales}
	if f.Sales == nil {
		f.Sales = []rareSale{}
	}
	sort.SliceStable(f.Sales, func(i, j int) bool { return f.Sales[i].At < f.Sales[j].At })
	b, err := json.Marshal(f)
	if err == nil {
		flushStateWrites(m.path)
		err = writeFileSynced(m.path, b)
	}
	if err != nil {
		log.Printf("rare stock %s: %v", m.path, err)
		return false
	}
	return true
}
