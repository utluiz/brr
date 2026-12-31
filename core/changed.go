package core

import (
	"os"
	"path/filepath"
	"time"
)

// fileIdentity is what the system knows an item by, whatever its name:
// see fileID. It is not known on every system, nor of every item.
type fileIdentity struct {
	known        bool
	disk, number uint64
}

// seen is what a preview knew of an item when its folder was read: enough
// to tell, before a run, whether the item of that name is still that one.
// A plan that was not made from a reading of the disk knows nothing, and
// its run asks nothing.
type seen struct {
	known      bool
	nonRegular bool
	size       int64
	modTime    time.Time
	id         fileIdentity
}

func seenOf(entry *FileEntry) seen {
	return seen{known: !entry.ModTime.IsZero(), nonRegular: entry.NonRegular, size: entry.Size, modTime: entry.ModTime, id: entry.id}
}

// looks reports whether an item on disk looks like the one that was seen:
// of the same kind and, for anything but a folder, of the same size and
// date. The size and the date of a folder change with what it holds,
// which a run over its contents changes itself.
func (s seen) looks(info os.FileInfo, isDir bool) bool {
	if info.IsDir() != isDir {
		return false
	}
	if isDir {
		return true
	}
	return !info.Mode().IsRegular() == s.nonRegular && info.Size() == s.size && info.ModTime().Equal(s.modTime)
}

// disk is what a check asks the disk with. Tests stand in for it.
type disk struct {
	lstat func(string) (os.FileInfo, error)
	list  func(string) ([]os.DirEntry, error)
	id    func(os.FileInfo) fileIdentity
}

var theDisk = disk{lstat: os.Lstat, list: os.ReadDir, id: fileID}

// is reports whether an item on disk is the very one with an identity, as
// far as the disk says. Where either is unknown there is nothing to hold
// against the item. A disk that numbers an item anew each time it is asked
// says nothing either: the item is asked about once more, and two answers
// that differ from each other count for none.
func (d disk) is(id fileIdentity, info os.FileInfo, path string) bool {
	now := d.id(info)
	if !id.known || !now.known || now == id {
		return true
	}
	again, err := d.lstat(path)
	return err == nil && d.id(again) != now
}

// listings reads a folder once, for the items of it that are asked about.
type listings struct {
	list func(string) ([]os.DirEntry, error)
	read map[string]map[string]os.DirEntry
}

// of is what the listing of a folder says of an item in it.
func (l *listings) of(dir, name string) (os.FileInfo, bool) {
	entries, read := l.read[dir]
	if !read {
		entries = map[string]os.DirEntry{}
		if all, err := l.list(dir); err == nil {
			for _, entry := range all {
				entries[entry.Name()] = entry
			}
		}
		if l.read == nil {
			l.read = map[string]map[string]os.DirEntry{}
		}
		l.read[dir] = entries
	}
	entry, ok := entries[name]
	if !ok {
		return nil, false
	}
	info, err := entry.Info()
	return info, err == nil
}

// unlike reports whether what the disk says of the item under a path is
// no longer what the preview saw of that item.
//
// Where the item does not look as it was seen, the listing of its folder
// is asked as well: on Windows a listing can lag behind the file, so a
// file that was listed with an old size is not one that changed. Only an
// item that both say is another one counts.
func (d disk) unlike(it *PlanItem, now os.FileInfo, path string, in *listings) bool {
	looks := it.seen.looks(now, it.IsDir)
	if !looks {
		lagging, ok := in.of(filepath.Dir(path), filepath.Base(path))
		looks = ok && it.seen.looks(lagging, it.IsDir)
	}
	return !looks || !d.is(it.seen.id, now, path)
}

// track is what a run knows of the items it touches: what the disk said
// of each the last time the run asked, under the name the item had then.
// The run looks at an item with it before each of its steps, and before it
// puts the item back.
type track struct {
	d     disk
	plan  *Plan
	found []os.FileInfo
	// absent marks the items that were not there to ask about when the
	// run began, and lost those that were not there, or not as they had
	// been, right after a step of the run.
	absent, lost []bool
}

// changedSince lists the items that a run would touch and that are no
// longer what the preview saw: another program replaced or edited them
// since. The run would give the new name, or the new tags, to a file that
// nobody previewed. The other value keeps what the disk said of each item,
// for the looks at it during the run.
//
// An item that is gone, or cannot be asked about, is left to the run,
// which says so itself at the step of that item.
func (d disk) changedSince(plan *Plan) (changed []int, items *track) {
	n := len(plan.Items)
	items = &track{d: d, plan: plan, found: make([]os.FileInfo, n), absent: make([]bool, n), lost: make([]bool, n)}
	in := &listings{list: d.list}
	for i := range plan.Items {
		it := &plan.Items[i]
		if !it.seen.known || !(it.Changed() || it.Updated()) {
			continue
		}
		path := filepath.Join(it.Dir, it.From)
		now, err := d.lstat(path)
		if err != nil {
			items.absent[i] = true
			continue
		}
		if items.found[i] = now; d.unlike(it, now, path, in) {
			changed = append(changed, i)
		}
	}
	return changed, items
}

// look says why a step must leave the item under a path alone, or nothing
// when the item is the one that the run last saw there. A run looks at
// each item with it right before each of the item's steps, and before it
// puts the item back: a long run leaves another program the time to put
// something else under a name.
//
// An item that cannot be asked about is not touched: the reason is the
// one the disk gave. One that was not there when the run began has
// nothing to be compared with but the preview: what has the name by now
// is held to what the preview saw, so that a file which took the place of
// one that is gone is not renamed for it. One that the run lost right
// after a step, see renamed, is no longer the run's to touch, whatever
// has the name by now. Of an item of a plan that was not made from a reading of
// the disk, nothing is asked: see seen.
func (t *track) look(item int, path string) error {
	it := &t.plan.Items[item]
	switch {
	case !it.seen.known:
		return nil
	case t.lost[item]:
		return errTagMeanwhile
	}
	now, err := t.d.lstat(path)
	if err != nil {
		return err
	}
	if !t.absent[item] {
		if !t.d.alike(t.found[item], now, path) {
			return errTagMeanwhile
		}
		return nil
	}
	if t.d.unlike(it, now, path, &listings{list: t.d.list}) {
		return errTagMeanwhile
	}
	t.found[item], t.absent[item] = now, false
	return nil
}

// renamed notes what the disk says of an item under the name that a step
// of the run just gave it. The next look compares with that, under the
// same name: a disk may know a file by another number once it is renamed.
//
// What has the new name must be as the item was under the old one: of the
// same kind and, unless it is a folder, as long. No rename changes these,
// where a folder kept by a service on the network may give a renamed file
// another date. An item that is not there, or is not as it was, is one
// that another program took or replaced in the moment since the rename:
// it is lost to the run, see look.
func (t *track) renamed(item int, path string) {
	if !t.plan.Items[item].seen.known {
		return
	}
	was := t.found[item]
	now, err := t.d.lstat(path)
	ok := err == nil && (was == nil || now.Mode().Type() == was.Mode().Type() && (was.IsDir() || now.Size() == was.Size()))
	if !ok {
		now = nil
	}
	t.found[item], t.absent[item], t.lost[item] = now, false, !ok
}

// written notes what the disk says of an item that a step of the run just
// wrote into, which changed its size and its date. One that is not there
// to ask about is lost to the run: see look.
func (t *track) written(item int, path string) {
	if !t.plan.Items[item].seen.known {
		return
	}
	now, err := t.d.lstat(path)
	if err != nil {
		now = nil
	}
	t.found[item], t.absent[item], t.lost[item] = now, false, err != nil
}

// alike reports whether what the disk says of an item now is what it said
// of it before, under the same name: an item of the same kind, the very
// same one where the disk says which it is and, for anything but a
// folder, as long and of the same date. Both times the disk is asked in
// the same way, so no listing lags between them.
func (d disk) alike(was, now os.FileInfo, path string) bool {
	if now.Mode().Type() != was.Mode().Type() || !d.is(d.id(was), now, path) {
		return false
	}
	return was.IsDir() || now.Size() == was.Size() && now.ModTime().Equal(was.ModTime())
}
