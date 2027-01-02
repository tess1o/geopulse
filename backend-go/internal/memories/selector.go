package memories

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	mostCards     = 5
	longestEvent  = 31 * 24 * time.Hour // a named trip that is longer does not swallow what happened in it
	leadCityVisit = 4 * time.Hour
)

// cluster is what belongs together and becomes one card. The head gives it the headline.
type cluster struct {
	parts []*candidate
	head  *candidate
}

func newCluster(c *candidate) *cluster { return &cluster{[]*candidate{c}, c} }

func (c *cluster) add(part *candidate) {
	c.parts = append(c.parts, part)
	if part.kind < c.head.kind {
		c.head = part
	}
}

// driver is the part because of which it is shown this week, or nil.
func (c *cluster) driver() *candidate {
	if c.head.qualifies {
		return c.head
	}
	var best *candidate
	for _, p := range c.parts {
		if p.qualifies && (best == nil || p.kind < best.kind) {
			best = p
		}
	}
	return best
}

func (c *cluster) span() time.Duration { return c.head.end.Sub(c.head.start) }

func (c *cluster) absorbs() bool {
	return c.head.kind != namedTrip && c.head.kind != label || c.span() <= longestEvent
}

// weighed is the part that says how important it is, and has the facts.
func (c *cluster) weighed() *candidate {
	if i := slices.IndexFunc(c.parts, func(p *candidate) bool { return p.kind == away }); i >= 0 {
		return c.parts[i]
	}
	return c.head
}

func ofKind(all []*candidate, k kind) (some []*candidate) {
	for _, c := range all {
		if c.kind == k {
			some = append(some, c)
		}
	}
	slices.SortStableFunc(some, func(a, b *candidate) int { return cmp.Or(a.start.Compare(b.start), cmp.Compare(a.id, b.id)) })
	return some
}

func overlap(a, b *candidate) time.Duration {
	start, end := a.start, a.end
	if b.start.After(start) {
		start = b.start
	}
	if b.end.Before(end) {
		end = b.end
	}
	return max(0, end.Sub(start).Truncate(time.Second))
}

func clusters(all []*candidate) (found []*cluster) {
	byLabel := map[int64]*cluster{}
	for _, t := range ofKind(all, namedTrip) {
		c := newCluster(t)
		found = append(found, c)
		if t.labelID != nil {
			byLabel[*t.labelID] = c
		}
	}
	for _, l := range ofKind(all, label) {
		if c := byLabel[l.id]; c != nil {
			c.add(l)
		} else {
			found = append(found, newCluster(l))
		}
	}
	named := slices.Clone(found)
	for _, j := range ofKind(all, away) { // belongs to the named one it shares most time with
		var best *cluster
		for _, c := range named {
			if c.absorbs() && overlap(c.head, j) > 0 && (best == nil || cmp.Or(cmp.Compare(overlap(best.head, j), overlap(c.head, j)), c.head.start.Compare(best.head.start), cmp.Compare(c.head.id, best.head.id)) < 0) {
				best = c
			}
		}
		if best != nil {
			best.add(j)
		} else {
			found = append(found, newCluster(j))
		}
	}
	for _, k := range []kind{cityVisit, longTrip, note, firstCountry, firstCity, rediscover} {
		for _, one := range ofKind(all, k) { // belongs to the shortest it is in
			var best *cluster
			for _, c := range found {
				if k != rediscover && c.absorbs() && c.head.contains(one.start) && (best == nil || cmp.Or(cmp.Compare(c.span().Truncate(time.Second), best.span().Truncate(time.Second)), c.head.start.Compare(best.head.start), cmp.Compare(c.head.kind, best.head.kind), cmp.Compare(c.head.id, best.head.id)) < 0) {
					best = c
				}
			}
			if best != nil {
				best.add(one)
			} else if one.qualifies {
				found = append(found, newCluster(one))
			}
		}
	}
	return found
}

// hides tells whether the user does not want to see this.
func (r *Rule) hides(c *cluster) bool {
	return slices.ContainsFunc(c.parts, func(p *candidate) bool {
		switch r.Kind {
		case "MEMORY":
			return r.SubjectKey == p.key
		case "EVENT": // on days that touch, because a rebuild may move it a little
			target := r.SubjectKey
			if i := strings.LastIndex(target, "@"); i >= 0 {
				target = target[:i]
			}
			return p.target != "" && p.target == target && r.touches(p)
		case "DATES":
			return p.qualifies && p.kind != rediscover && r.touches(p)
		}
		return p.isAt(r.SubjectKey)
	})
}

func (r *Rule) touches(p *candidate) bool {
	return r.DateFrom != nil && r.DateTo != nil && p.first <= *r.DateTo && p.last >= *r.DateFrom
}

// tier puts what the user has made themselves first.
func (c *cluster) tier() int {
	tiers := map[kind]int{namedTrip: 1, label: 1, note: 1, firstCountry: 2, away: 3, firstCity: 4, cityVisit: 5, longTrip: 5, rediscover: 6}
	best := 6
	for _, p := range c.parts {
		best = min(best, tiers[p.kind])
	}
	return best
}

func compareClusters(a, b *cluster) int {
	later := func(c *cluster) int {
		if c.driver().startsInWeek {
			return 0
		}
		return 1
	}
	return cmp.Or(cmp.Compare(a.tier(), b.tier()), cmp.Compare(later(a), later(b)), cmp.Compare(b.weighed().weight, a.weighed().weight), cmp.Compare(b.weighed().second, a.weighed().second),
		cmp.Compare(a.driver().first, b.driver().first), strings.Compare(a.key(), b.key()))
}

// choose returns the cards and how many others the user has hidden.
func choose(all []*candidate, rules []Rule, profile *time.Location) (cards []card, hidden int) {
	cards = []card{}
	var visible []*cluster
	for _, c := range clusters(all) {
		switch {
		case c.driver() == nil:
		case slices.ContainsFunc(rules, func(r Rule) bool { return r.hides(c) }):
			hidden++
		default:
			visible = append(visible, c)
		}
	}
	slices.SortStableFunc(visible, compareClusters)
	headlines, again := map[string]bool{}, false
	for _, c := range visible {
		isAgain := c.head.kind == rediscover
		if len(cards) == mostCards || isAgain && again || c.head.headline != "" && headlines[c.head.headline] {
			continue
		}
		headlines[c.head.headline] = true
		again = again || isAgain
		cards = append(cards, c.card(profile))
	}
	return cards, hidden
}

func (c *cluster) key() string {
	h := c.head
	if h.key != "" {
		return h.key
	}
	target := h.target
	if target == "" {
		target = strings.ToLower(subjects[h.kind])
	}
	return target + "@" + dates(h)
}

func dates(c *candidate) string { return fmt.Sprint(c.first, "/", c.last) }

// leads tells whether the card is worth a large picture.
func (c *cluster) leads() bool {
	return c.head.kind != rediscover && slices.ContainsFunc(c.parts, func(p *candidate) bool {
		switch p.kind {
		case away:
			return p.nights != nil && *p.nights > 0
		case cityVisit:
			return p.notRoutine >= int64(leadCityVisit/time.Second)
		case longTrip, rediscover:
			return false
		}
		return true
	})
}

// subject of a visit is the place when nobody knows its city.
func (c *candidate) subject() string {
	if c.kind == cityVisit && c.city == "" {
		return "PLACE_VISIT"
	}
	return subjects[c.kind]
}

func (c *cluster) card(profile *time.Location) card {
	h, d, w := c.head, c.driver(), c.weighed()
	by := d
	if h.qualifies {
		by = h
	}
	out := card{Key: c.key(), Type: "PAST_WEEK", Subject: memorySubject(h.subject()), YearsAgo: d.yearsAgo, StartsInWeek: d.startsInWeek, First: h.first, Last: h.last,
		Timezone: h.zone.String(), ZoneUnknown: h.zoneUnknown, Headline: h.headline, Address: h.address, Lead: c.leads(), HideTargets: c.hideTargets()}
	switch by.kind {
	case namedTrip, label:
		out.Type = "ANNIVERSARY"
	case firstCountry, firstCity:
		out.Type = "FIRST_VISIT"
	case rediscover:
		out.Type = "REDISCOVER"
	}
	f := &out.Facts
	f.Nights, f.Places, f.Movement, f.VisitDays, f.FirstVisit, f.LastVisit, f.City, f.Country = w.nights, w.places, w.movement, h.visitDays, h.firstVisit, h.lastVisit, h.city, h.country
	f.PlaceCount, f.Longest = h.placeCount, h.longest
	if w.nights != nil {
		f.AtLeast = &w.atLeast
	}
	if w.meters > 0 {
		f.Km = new(round(float64(w.meters) / 1000))
	}
	if w.fromHome != nil {
		f.KmFromHome = new(round(float64(round(*w.fromHome)) / 1000))
	}
	if w.seconds > 0 {
		f.Minutes = new(w.seconds / 60)
	}
	for _, p := range c.parts {
		if p != h && (p.kind == firstCountry || p.kind == firstCity) {
			out.Badges = append(out.Badges, badge{badgeType(subjects[p.kind]), p.headline})
		}
		if p.kind == note && (out.latest == nil || cmp.Or(p.start.Compare(out.latest.start), cmp.Compare(p.id, out.latest.id)) > 0) {
			out.latest, out.Note = p, &noteText{p.id, p.title, p.text}
		}
	}
	if h.kind != rediscover {
		out.Photos = &window{h.start, h.end}
		if !h.end.After(h.start) {
			out.Photos = &window{h.first.start(h.zone).UTC(), (h.first + 1).start(h.zone).UTC()}
		}
	}
	switch h.kind {
	case namedTrip:
		out.Action = action{Type: "TRIP", TripID: h.id}
	case rediscover:
		out.Action = action{Type: "PLACE", PlaceType: h.placeType, PlaceID: h.placeID}
	default:
		out.Action = action{Type: "TIMELINE", Start: new(dayOf(h.start, profile)), End: new(dayOf(h.lastMoment(), profile))}
		if h.kind == away || h.kind == cityVisit || h.kind == firstCountry || h.kind == firstCity {
			out.Action.Focus = h.focus
		}
	}
	return out
}

// hideTargets is what the user can choose from when they do not want to see something again.
func (c *cluster) hideTargets() []hideTarget {
	h := c.head
	inferred := h
	if !h.kind.inferred() {
		inferred = nil
		if i := slices.IndexFunc(c.parts, func(p *candidate) bool { return p.kind.inferred() }); i >= 0 {
			inferred = c.parts[i]
		}
	}
	targets := []hideTarget{}
	if h.key != "" {
		text := h.headline
		if h.kind == week { // which has no name
			text = dates(h)
		}
		targets = append(targets, hideTarget{Kind: "MEMORY", SubjectKey: h.key, Label: text})
	} else if inferred != nil && inferred.target != "" {
		targets = append(targets, hideTarget{"EVENT", inferred.target + "@" + dates(inferred), h.headline, &inferred.first, &inferred.last})
	}
	located := h
	if len(h.locations) == 0 {
		located = inferred
	}
	if located != nil {
		seen := map[string]bool{}
		for _, l := range located.locations {
			kind := "PLACE"
			if prefix, _, _ := strings.Cut(l.key, ":"); prefix == "city" || prefix == "country" {
				kind = strings.ToUpper(prefix)
			}
			if !seen[kind] && l.label != "" {
				targets = append(targets, hideTarget{Kind: ruleKind(kind), SubjectKey: l.key, Label: l.label})
			}
			seen[kind] = true
		}
	}
	if h.kind != rediscover && h.kind != firstCountry && h.kind != firstCity {
		targets = append(targets, hideTarget{"DATES", "dates:" + dates(h), dates(h), &h.first, &h.last})
	}
	return targets
}
