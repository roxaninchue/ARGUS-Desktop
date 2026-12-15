package flashcards

// Learn app (v0.34): browse and edit cards, manage decks, cram practice, the next
// interval each grade would give, and a small review log for streaks and stats.
// The log lives in ~/.argus/flashcards-log.json as one counter per day.

import (
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// Day is one day's review counts.
type Day struct {
	Date     string `json:"date"` // YYYY-MM-DD, local
	Reviewed int    `json:"reviewed"`
	Correct  int    `json:"correct"` // graded hard, good or easy
}

// Stats is the Learn app's Stats tab and Today header.
type Stats struct {
	Streak    int    `json:"streak"`    // days in a row with at least one review, ending today or yesterday
	Best      int    `json:"best"`      // longest streak in the log
	Today     int    `json:"today"`     // reviews today
	Total     int    `json:"total"`     // cards
	Due       int    `json:"due"`       // due now, every deck
	New       int    `json:"new"`       // never reviewed
	Learning  int    `json:"learning"`  // reviewed, interval under 21 days
	Mature    int    `json:"mature"`    // interval 21 days or more
	Retention int    `json:"retention"` // % correct over the last 30 days (-1 = no reviews)
	Days      []Day  `json:"days"`      // the last 84 days, oldest first (heatmap)
	Forecast  []int  `json:"forecast"`  // cards coming due on each of the next 7 days (0 = today)
	Weak      []Card `json:"weak"`      // up to 5 cards forgotten most often
}

func logFile() string { return filepath.Join(config.Dir(), "flashcards-log.json") }

func loadLog() map[string]*Day {
	m := map[string]*Day{}
	b, err := os.ReadFile(logFile())
	if err != nil {
		return m
	}
	var ds []Day
	_ = json.Unmarshal(b, &ds)
	for i := range ds {
		d := ds[i]
		m[d.Date] = &d
	}
	return m
}

func saveLog(m map[string]*Day) error {
	ds := make([]Day, 0, len(m))
	for _, d := range m {
		ds = append(ds, *d)
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i].Date < ds[j].Date })
	if len(ds) > 400 { // about a year is plenty
		ds = ds[len(ds)-400:]
	}
	b, _ := json.Marshal(ds)
	if err := os.MkdirAll(filepath.Dir(logFile()), 0o700); err != nil {
		return err
	}
	tmp := logFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, logFile())
}

// logReview counts one review in today's entry. The caller holds mu.
func logReview(grade int) {
	m := loadLog()
	k := Now().Format("2006-01-02")
	d := m[k]
	if d == nil {
		d = &Day{Date: k}
		m[k] = d
	}
	d.Reviewed++
	if grade > 0 {
		d.Correct++
	}
	_ = saveLog(m)
}

// schedule is Review's arithmetic without saving: the card after grade.
func schedule(c Card, grade int, now time.Time) Card {
	q := []float64{1, 3, 4, 5}[grade]
	if grade == 0 {
		c.Reps, c.Interval = 0, 0
		c.Lapses++
		c.Due = now.Add(10 * time.Minute)
	} else {
		switch c.Reps {
		case 0:
			c.Interval = 1
		case 1:
			c.Interval = 3
		default:
			c.Interval = int(float64(c.Interval)*c.Ease + 0.5)
		}
		if grade == 1 {
			c.Interval = max(1, c.Interval*2/3)
		}
		if grade == 3 {
			c.Interval = c.Interval*13/10 + 1
		}
		c.Reps++
		c.Due = now.AddDate(0, 0, c.Interval)
	}
	c.Ease += 0.1 - (5-q)*(0.08+(5-q)*0.02)
	if c.Ease < 1.3 {
		c.Ease = 1.3
	}
	return c
}

// NextIntervals is how far away each grade (again, hard, good, easy) would put the card,
// in days; 0 means ten minutes.
func NextIntervals(c Card) []int {
	out := make([]int, 4)
	for g := 1; g < 4; g++ {
		out[g] = schedule(c, g, Now()).Interval
	}
	return out
}

func withNext(cs []Card) []Card {
	for i := range cs {
		cs[i].Next = NextIntervals(cs[i])
	}
	return cs
}

// Cards returns every card in deck ("" = every deck), newest first.
func Cards(deck string) []Card {
	mu.Lock()
	defer mu.Unlock()
	out := []Card{}
	for _, c := range load() {
		if deck == "" || c.Deck == deck {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Added.After(out[j].Added) })
	return out
}

// Practice returns up to n cards of deck in random order, due or not (cram mode; the
// Learn app does not grade them, so the schedule is untouched). Starred cards only when starred is set.
func Practice(deck string, n int, starred bool) []Card {
	all := Cards(deck)
	out := all[:0]
	for _, c := range all {
		if !starred || c.Starred {
			out = append(out, c)
		}
	}
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return withNext(out)
}

// AddOne adds a single card and returns it.
func AddOne(deck, front, back string) (Card, error) {
	front, back = clean(front, 600), clean(back, 2000)
	if front == "" || back == "" {
		return Card{}, errors.New("a card needs a front and a back")
	}
	n, err := Add(deck, "", [][2]string{{front, back}})
	if err != nil {
		return Card{}, err
	}
	if n == 0 {
		return Card{}, errors.New("that deck already has a card with this front")
	}
	mu.Lock()
	defer mu.Unlock()
	cs := load()
	for i := len(cs) - 1; i >= 0; i-- {
		if cs[i].Front == front {
			return cs[i], nil
		}
	}
	return Card{}, nil
}

// Import adds cards from text, one per line as "front :: back" or "front<TAB>back".
// Returns how many were added and how many lines were skipped.
func Import(deck, text string) (int, int, error) {
	var cards [][2]string
	skipped := 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		f, b, ok := strings.Cut(line, "::")
		if !ok {
			f, b, ok = strings.Cut(line, "\t")
		}
		if !ok {
			skipped++
			continue
		}
		cards = append(cards, [2]string{strings.TrimSpace(strings.TrimLeft(f, "-*0123456789. ")), strings.TrimSpace(b)})
	}
	n, err := Add(deck, "import", cards)
	return n, skipped + len(cards) - n, err
}

func edit(id string, fn func(*Card) error) (Card, error) {
	mu.Lock()
	defer mu.Unlock()
	cs := load()
	for i := range cs {
		if cs[i].ID == id {
			if err := fn(&cs[i]); err != nil {
				return Card{}, err
			}
			return cs[i], save(cs)
		}
	}
	return Card{}, errors.New("no such card")
}

// Update changes a card's text (its schedule stays).
func Update(id, front, back string) (Card, error) {
	front, back = clean(front, 600), clean(back, 2000)
	if front == "" || back == "" {
		return Card{}, errors.New("a card needs a front and a back")
	}
	return edit(id, func(c *Card) error { c.Front, c.Back = front, back; return nil })
}

// Star marks or unmarks a card.
func Star(id string, on bool) (Card, error) {
	return edit(id, func(c *Card) error { c.Starred = on; return nil })
}

// Reset makes a card new again.
func Reset(id string) (Card, error) {
	return edit(id, func(c *Card) error {
		c.Ease, c.Interval, c.Reps, c.Lapses, c.Due = 2.5, 0, 0, 0, Now()
		return nil
	})
}

// RenameDeck moves every card of old into name (merging when name exists).
func RenameDeck(old, name string) error {
	name = clean(name, 80)
	if name == "" {
		return errors.New("give the deck a name")
	}
	mu.Lock()
	defer mu.Unlock()
	cs := load()
	for i := range cs {
		if cs[i].Deck == old {
			cs[i].Deck = name
		}
	}
	return save(cs)
}

// DeleteDeck removes a deck and its cards.
func DeleteDeck(name string) error {
	mu.Lock()
	defer mu.Unlock()
	cs := load()
	out := cs[:0]
	for _, c := range cs {
		if c.Deck != name {
			out = append(out, c)
		}
	}
	return save(out)
}

// GetStats builds the Stats tab.
func GetStats() Stats {
	mu.Lock()
	defer mu.Unlock()
	now := Now()
	st := Stats{Retention: -1, Forecast: make([]int, 7)}
	cs := load()
	st.Total = len(cs)
	y, mo, d := now.Date()
	midnight := time.Date(y, mo, d, 0, 0, 0, 0, now.Location())
	for _, c := range cs {
		switch {
		case c.Reps == 0 && c.Lapses == 0 && c.Interval == 0:
			st.New++
		case c.Interval >= 21:
			st.Mature++
		default:
			st.Learning++
		}
		if !c.Due.After(now) {
			st.Due++
			st.Forecast[0]++
		} else if k := int(c.Due.Sub(midnight).Hours() / 24); k >= 0 && k < 7 {
			st.Forecast[k]++
		}
	}
	weak := append([]Card(nil), cs...)
	sort.SliceStable(weak, func(i, j int) bool { return weak[i].Lapses > weak[j].Lapses })
	for _, c := range weak {
		if c.Lapses == 0 || len(st.Weak) == 5 {
			break
		}
		st.Weak = append(st.Weak, c)
	}

	m := loadLog()
	for i := 83; i >= 0; i-- {
		k := midnight.AddDate(0, 0, -i).Format("2006-01-02")
		if dd := m[k]; dd != nil {
			st.Days = append(st.Days, *dd)
		} else {
			st.Days = append(st.Days, Day{Date: k})
		}
	}
	if t := m[midnight.Format("2006-01-02")]; t != nil {
		st.Today = t.Reviewed
	}
	rev, ok := 0, 0
	for i := 0; i < 30; i++ {
		if dd := m[midnight.AddDate(0, 0, -i).Format("2006-01-02")]; dd != nil {
			rev += dd.Reviewed
			ok += dd.Correct
		}
	}
	if rev > 0 {
		st.Retention = ok * 100 / rev
	}
	// Streak: count back from today (or yesterday, when today has nothing yet).
	start := 0
	if st.Today == 0 {
		start = 1
	}
	for i := start; ; i++ {
		dd := m[midnight.AddDate(0, 0, -i).Format("2006-01-02")]
		if dd == nil || dd.Reviewed == 0 {
			break
		}
		st.Streak++
	}
	// Best streak over the whole log.
	keys := make([]string, 0, len(m))
	for k, dd := range m {
		if dd.Reviewed > 0 {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	run := 0
	var prev time.Time
	for _, k := range keys {
		t, err := time.ParseInLocation("2006-01-02", k, now.Location())
		if err != nil {
			continue
		}
		if !prev.IsZero() && t.Sub(prev) <= 25*time.Hour {
			run++
		} else {
			run = 1
		}
		prev = t
		st.Best = max(st.Best, run)
	}
	st.Best = max(st.Best, st.Streak)
	return st
}
