package correction

import (
	"cmp"
	"context"
	"slices"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
)

// undo takes back a correction. Later corrections that were made on its events are undone too with cascade, or prevent
// it. A correction that this one had replaced applies again.
func (e *editor) undo(ctx context.Context, id uuid.UUID, cascade bool) ([]*generation.Edit, error) {
	group := e.group(id)
	if len(group) == 0 {
		return nil, notFound()
	}
	slices.Reverse(group)
	for _, edit := range group {
		if edit.Status != active {
			return nil, invalid("Only an active correction can be undone")
		}
		later := e.dependents(edit)
		if !cascade && len(later) > 0 {
			return nil, dependentConflict(later[0])
		}
		if edit.BeforeValues == nil {
			edit.BeforeValues = &generation.BeforeValues{}
		}
		edit.BeforeValues.CascadeUndoneSequences = nil
		from, to := edit.AffectedFrom, edit.AffectedTo
		for _, l := range later {
			edit.BeforeValues.CascadeUndoneSequences = append(edit.BeforeValues.CascadeUndoneSequences, l.Seq)
			from, to = min(from, l.AffectedFrom), max(to, l.AffectedTo)
			if err := e.setStatus(ctx, l, reverted, l.SupersededBy); err != nil {
				return nil, err
			}
		}
		if err := e.store.saveBefore(ctx, edit); err != nil {
			return nil, err
		}
		if err := e.setStatus(ctx, edit, reverted, edit.SupersededBy); err != nil {
			return nil, err
		}
		if err := e.requestRebuild(ctx, from, to); err != nil {
			return nil, err
		}
	}
	for _, old := range e.find(func(old *generation.Edit) bool { return old.Status == superseded && replacedBy(old, group) }) {
		if err := e.activate(ctx, old, old.SupersededBy); err != nil {
			return nil, err
		}
	}
	return group, nil
}

func replacedBy(old *generation.Edit, group []*generation.Edit) bool {
	return old.SupersededBy != nil && slices.ContainsFunc(group, func(edit *generation.Edit) bool { return edit.ID == *old.SupersededBy })
}

// restore applies an undone correction again, with the later ones that were undone together with it.
func (e *editor) restore(ctx context.Context, id uuid.UUID) ([]*generation.Edit, error) {
	group := e.group(id)
	if len(group) == 0 {
		return nil, notFound()
	}
	if slices.ContainsFunc(group, func(edit *generation.Edit) bool { return edit.Status != reverted }) {
		return nil, invalid("Only a completely reverted correction can be restored")
	}
	var together []int64
	for _, edit := range group {
		if err := e.restoreOne(ctx, edit); err != nil {
			return nil, err
		}
		if edit.BeforeValues != nil {
			together = append(together, edit.BeforeValues.CascadeUndoneSequences...)
		}
	}
	later := e.find(func(edit *generation.Edit) bool {
		return edit.Status == reverted && slices.Contains(together, edit.Seq)
	})
	for _, edit := range later {
		if err := e.restoreOne(ctx, edit); err != nil {
			return nil, err
		}
	}
	return slices.Concat(group, later), nil
}

func (e *editor) restoreOne(ctx context.Context, edit *generation.Edit) error {
	// What this correction had replaced applies now, after it was undone
	for _, old := range e.find(func(old *generation.Edit) bool {
		return old.Status == active && replacedBy(old, []*generation.Edit{edit})
	}) {
		if err := e.setStatus(ctx, old, superseded, old.SupersededBy); err != nil {
			return err
		}
	}
	others := e.find(func(o *generation.Edit) bool {
		return o.Status == active && o.AffectedFrom < edit.AffectedTo && o.AffectedTo > edit.AffectedFrom
	})
	for _, seq := range edit.Prerequisites() {
		if !slices.ContainsFunc(others, func(o *generation.Edit) bool { return o.Seq == seq }) {
			return conflict("Restore the earlier corrections before restoring this edit", nil)
		}
	}
	for _, o := range others {
		// Earlier corrections were there when this one was made, except for inserted events that were undone at that time.
		if o.Seq < edit.Seq && !(edit.Kind.Inserts() && o.Kind.Inserts()) || slices.Contains(edit.Prerequisites(), o.Seq) {
			continue
		}
		clash, err := e.restoreClash(ctx, o, edit)
		if err != nil {
			return err
		}
		if clash {
			return conflict("A newer timeline edit conflicts with this restore", map[string]any{"conflictingEditId": o.ID})
		}
	}
	return e.activate(ctx, edit, nil)
}

func (e *editor) restoreClash(ctx context.Context, o, edit *generation.Edit) (bool, error) {
	if !edit.Kind.Inserts() {
		return e.conflicts(ctx, o, edit)
	}
	if !o.Kind.Inserts() || o.AnchorStart >= edit.AnchorEnd || o.AnchorEnd <= edit.AnchorStart {
		return false, nil
	}
	nested := edit.AnchorStart >= o.AnchorStart && edit.AnchorEnd <= o.AnchorEnd
	contains := o.AnchorStart >= edit.AnchorStart && o.AnchorEnd <= edit.AnchorEnd
	return !nested && !contains, nil
}

// replaceable returns a group if a new correction may take its place.
func (e *editor) replaceable(id uuid.UUID) ([]*generation.Edit, error) {
	group := e.group(id)
	if len(group) == 0 {
		return nil, notFound()
	}
	for _, edit := range group {
		if edit.Status != active {
			return nil, invalid("Only an active correction can be replaced")
		}
		for _, later := range e.dependents(edit) {
			if later.GroupID != id {
				return nil, dependentConflict(later)
			}
		}
	}
	return group, nil
}

// dependents are the active edits that make no sense without this one, in order. A group stays together.
func (e *editor) dependents(edit *generation.Edit) []*generation.Edit {
	var found []*generation.Edit
	needs := func(x *generation.Edit) bool {
		return slices.ContainsFunc(x.Prerequisites(), func(seq int64) bool {
			return seq == edit.Seq || slices.ContainsFunc(found, func(f *generation.Edit) bool { return f.Seq == seq })
		})
	}
	for grown := true; grown; {
		grown = false
		for _, x := range e.history {
			if x.Status != active || x == edit || slices.Contains(found, x) || !needs(x) {
				continue
			}
			for _, member := range e.group(x.GroupID) {
				if member.Status == active && member != edit && !slices.Contains(found, member) {
					found, grown = append(found, member), true
				}
			}
		}
	}
	slices.SortFunc(found, func(a, b *generation.Edit) int { return cmp.Compare(a.Seq, b.Seq) })
	return found
}

func dependentConflict(later *generation.Edit) error {
	return conflict("Undo the later correction first", map[string]any{"conflictingEditId": later.ID})
}

func (e *editor) activate(ctx context.Context, edit *generation.Edit, supersededBy *int64) error {
	if err := e.setStatus(ctx, edit, active, supersededBy); err != nil {
		return err
	}
	return e.requestRebuild(ctx, edit.AffectedFrom, edit.AffectedTo)
}

func (e *editor) setStatus(ctx context.Context, edit *generation.Edit, status string, supersededBy *int64) error {
	edit.Status, edit.SupersededBy = status, supersededBy
	return e.store.saveStatus(ctx, edit)
}

func (e *editor) requestRebuild(ctx context.Context, from, to Micros) error {
	return generation.RequestWindow(ctx, e.Tx, e.UserID, from, to)
}
