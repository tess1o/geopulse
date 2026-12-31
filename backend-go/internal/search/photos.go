package search

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/immich"
	"github.com/tess1o/geopulse/backend-go/internal/remember"
)

const (
	photoBudget   = 10 * time.Second // for the photos of one page
	maxCandidates = 100              // days that are looked at for one page
	batchDays     = 31               // that one request may span
	atOnce        = 4                // requests, when a page has days far from each other
	shownPhotos   = 6                // of a day
	smartSize     = 200
	smartPages    = 3
)

// library is the photo server of a user. Tests have others.
type library interface {
	Owner(ctx context.Context) (string, error)
	Owned(ctx context.Context, owner string, from, to time.Time) (immich.Photos, error)
	Smart(ctx context.Context, owner, text string, from, to time.Time, page, size int) (photos []immich.Photo, more bool, err error)
}

type connection struct {
	library
	key connectionKey
}

// connectionKey is another one when the user has changed the connection.
type connectionKey struct {
	userID, revision uuid.UUID
}

type smartKey struct {
	connectionKey
	text, zone string
	from, to   date
}

// photos remembers what is needed again when a user goes through the pages of a search.
type photos struct {
	owners *remember.Cache[connectionKey, string]
	smart  *remember.Cache[smartKey, photoDays]
	tried  *remember.Cache[connectionKey, bool] // whether the smart search works
}

func newPhotos() *photos {
	const ttl, most = 5 * time.Minute, 128
	return &photos{remember.New[connectionKey, string](ttl, most), remember.New[smartKey, photoDays](ttl, most), remember.New[connectionKey, bool](ttl, most)}
}

type photoDays map[date]*photoDay

type photoDay struct {
	count int
	shown []immich.Photo
}

func (days photoDays) add(p immich.Photo, zone *time.Location) {
	d := dayOf(p.TakenAt, zone)
	day := days[d]
	if day == nil {
		day = new(photoDay)
		days[d] = day
	}
	if day.count++; len(day.shown) < shownPhotos {
		day.shown = append(day.shown, p)
	}
}

// Error makes a status an error: why there are no photos.
func (s photoStatus) Error() string { return string(s) }

func statusOf(err error) photoStatus {
	if err == nil {
		return photosOK
	}
	if status, ok := errors.AsType[photoStatus](err); ok {
		return status
	}
	if code, ok := errors.AsType[immich.StatusError](err); ok && (code == 401 || code == 403) {
		return authFailed
	}
	return unavailable
}

func (p *photos) owner(ctx context.Context, c *connection) (string, error) {
	return p.owners.Get(ctx, c.key, func(ctx context.Context) (string, bool, error) {
		owner, err := c.Owner(ctx)
		return owner, true, err
	})
}

// hasSmart tries whether the server can search by what is on photos. A failure is remembered as well.
func (p *photos) hasSmart(ctx context.Context, c *connection) bool {
	works, err := p.tried.Get(ctx, c.key, func(ctx context.Context) (bool, bool, error) {
		_, _, err := c.Smart(ctx, "", "photo", time.Time{}, time.Time{}, 1, 1)
		return err == nil, true, nil
	})
	return works && err == nil
}

// smartDays returns the days with the photos that fit a text best.
func (p *photos) smartDays(ctx context.Context, c *connection, text string, from, to date, zone *time.Location) (photoDays, photoStatus) {
	days, err := p.smart.Get(ctx, smartKey{c.key, text, zone.String(), from, to}, func(ctx context.Context) (photoDays, bool, error) {
		limited, stop := context.WithTimeout(ctx, photoBudget)
		defer stop()
		owner, err := p.owner(limited, c)
		if err != nil {
			return nil, false, err
		}
		begin, end := from.start(zone), to.plus(1).start(zone)
		found, seen := photoDays{}, map[string]bool{}
		for page := 1; page <= smartPages; page++ {
			photos, more, err := c.Smart(ctx, owner, text, begin, end, page, smartSize)
			if code, ok := errors.AsType[immich.StatusError](err); ok && statusOf(code) != authFailed {
				return nil, false, smartNotAvailable
			}
			if err != nil {
				return nil, false, err
			}
			for _, photo := range photos {
				if len(seen) < smartSize && !seen[photo.ID] && !photo.TakenAt.Before(begin) && photo.TakenAt.Before(end) {
					seen[photo.ID] = true
					found.add(photo, zone)
				}
			}
			if !more || len(seen) == smartSize {
				break
			}
		}
		return found, true, nil
	})
	return days, statusOf(err)
}

// onDays loads the photos of some days, the latest first. It has an entry for each of them.
func (c *connection) onDays(ctx context.Context, owner string, days []date, zone *time.Location) (photoDays, error) {
	begin, end := days[len(days)-1].start(zone), days[0].plus(1).start(zone)
	photos, err := c.Owned(ctx, owner, begin, end)
	if err != nil {
		return nil, err
	}
	if photos.Truncated {
		return nil, sourceLimit
	}
	found := photoDays{}
	for _, photo := range photos.List {
		if !photo.TakenAt.Before(begin) && photo.TakenAt.Before(end) {
			found.add(photo, zone)
		}
	}
	wanted := photoDays{}
	for _, d := range days {
		if wanted[d] = found[d]; found[d] == nil {
			wanted[d] = new(photoDay)
		}
	}
	return wanted, nil
}

// batches splits days, the latest first, so that no part spans more than batchDays.
func batches(days []date) (parts [][]date) {
	for len(days) > 0 {
		oldest := days[0].plus(1 - batchDays)
		n := slices.IndexFunc(days, func(d date) bool { return d.before(oldest) })
		if n < 0 {
			n = len(days)
		}
		parts, days = append(parts, days[:n]), days[n:]
	}
	return parts
}

// photoPage is a page of days that were chosen by their photos.
type photoPage struct {
	days       []date
	photos     photoDays
	next       *date // where the next page goes on: before this day
	incomplete bool  // because the time was up
	retry      *date // where to try again after limitDay
	limitDay   *date // the day with too many photos
	status     photoStatus
}

// filter keeps the candidates that have photos, or those that have none. A day for which Immich has no answer is neither.
func (p *photos) filter(ctx context.Context, c *connection, zone *time.Location, candidates []date, limit int, with bool) photoPage {
	page := photoPage{photos: photoDays{}, status: photosOK}
	if len(candidates) == 0 {
		return page
	}
	ctx, stop := context.WithTimeout(ctx, photoBudget)
	defer stop()
	owner, err := p.owner(ctx, c)
	if err != nil {
		return photoPage{status: statusOf(err)}
	}
	parts := batches(candidates[:min(len(candidates), maxCandidates)])
	checked := 0
	for len(parts) > 0 && len(page.days) < limit {
		part := parts[0]
		found, err := c.onDays(ctx, owner, part, zone)
		switch {
		case err != nil && ctx.Err() != nil && checked > 0: // go on from here with the next page
			page.next, page.incomplete = &candidates[checked-1], true
			return page
		case statusOf(err) == sourceLimit && len(part) == 1:
			page.status, page.limitDay, page.retry = sourceLimit, &part[0], new(part[0].plus(1))
			return page
		case statusOf(err) == sourceLimit:
			half := len(part) / 2
			parts = append([][]date{part[:half], part[half:]}, parts[1:]...)
			continue
		case err != nil:
			return photoPage{status: statusOf(err)}
		}
		parts = parts[1:]
		for _, d := range part {
			checked++
			if (found[d].count > 0) == with {
				page.days, page.photos[d] = append(page.days, d), found[d]
				if len(page.days) == limit {
					break
				}
			}
		}
	}
	if checked < len(candidates) {
		page.next = &candidates[checked-1]
	}
	return page
}

// evidence loads the photos of a page of days. They are not needed for the page, so it does without those that take too long.
func (p *photos) evidence(ctx context.Context, c *connection, zone *time.Location, days []date) (photoDays, photoStatus) {
	ctx, stop := context.WithTimeout(ctx, photoBudget)
	defer stop()
	owner, err := p.owner(ctx, c)
	if err != nil {
		return nil, statusOf(err)
	}
	parts := batches(days)
	found, statuses := make([]photoDays, len(parts)), make([]photoStatus, len(parts))
	places := make(chan struct{}, atOnce)
	var all sync.WaitGroup
	for i, part := range parts {
		places <- struct{}{} // those before end at the latest when the time is up
		all.Go(func() {
			defer func() { <-places }()
			photos, err := c.onDays(ctx, owner, part, zone)
			found[i], statuses[i] = photos, statusOf(err)
		})
	}
	all.Wait()
	together, status := photoDays{}, photosOK
	for i := range parts {
		for d, day := range found[i] {
			together[d] = day
		}
		if status == photosOK || statuses[i] == sourceLimit {
			status = statuses[i]
		}
	}
	return together, status
}

// addPhotos puts photos into a day. Matched means that the query asked for them.
func (d *Day) addPhotos(photos *photoDay, matched bool) {
	d.Counts.Photos = &photos.count
	names := []string{}
	if matched {
		names = append(names, "photos")
	}
	for _, p := range photos.shown {
		d.Evidence = append(d.Evidence, Evidence{Kind: aPhoto, AssetID: p.ID, Matched: names, Start: p.TakenAt, Title: p.Name})
	}
	if photos.count > len(photos.shown) {
		d.HasMore[aPhoto] = true
	}
}
