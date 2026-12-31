package core

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Op is one rename on disk, inside one folder.
type Op struct {
	Dir  string `json:"dir"`
	From string `json:"from"`
	To   string `json:"to"`
	// Item is the plan item this step belongs to.
	Item int `json:"item"`
	// SameFile marks a rename that only changes case or Unicode form, where
	// the "existing" target is the file itself.
	SameFile bool `json:"same_file,omitempty"`
	// Tags makes the step one that writes into the file's tags and leaves
	// its name alone: From and To are the same.
	Tags []TagChange `json:"tags,omitempty"`
}

// Order turns a plan into renames that can run one after another. A name
// is always free when its turn comes: chains run from their free end, and
// a cycle (a→b, b→a) is opened by moving one member to a temporary name.
// Deeper folders come first, so a renamed folder never invalidates a path
// that is still to be used. Order does no I/O.
func Order(plan *Plan) []Op {
	type folderItems struct {
		dir   string
		items []int
	}
	var folders []*folderItems
	byDir := map[string]*folderItems{}
	for i := range plan.Items {
		item := &plan.Items[i]
		if !item.Changed() {
			continue
		}
		f := byDir[item.Dir]
		if f == nil {
			f = &folderItems{dir: item.Dir}
			byDir[item.Dir] = f
			folders = append(folders, f)
		}
		f.items = append(f.items, i)
	}
	sort.SliceStable(folders, func(a, b int) bool {
		return pathDepth(folders[a].dir) > pathDepth(folders[b].dir)
	})

	// What is written into the files comes first, while each has the name
	// the plan knows it by.
	var ops []Op
	for i := range plan.Items {
		if item := &plan.Items[i]; item.Updated() {
			ops = append(ops, Op{Dir: item.Dir, From: item.From, To: item.From, Item: i, Tags: item.Tags})
		}
	}
	temps := 0
	// The time in the name keeps it apart from a temporary file that a
	// crashed run left in the folder.
	tempName := func(n int) string {
		return fmt.Sprintf(".brr-%s-%d.tmp", strconv.FormatInt(time.Now().UnixNano(), 36), n)
	}
	for _, f := range folders {
		// holders: which items of the batch start with a given name. Mostly
		// one. A folder that tells accent forms apart can have two files
		// under what is one name here, and then a file that wants the name
		// waits for both.
		holders := make(map[string][]int, len(f.items))
		// used: the names of the batch, in lower case, which a temporary
		// name must not be.
		used := make(map[string]bool, 2*len(f.items))
		for _, i := range f.items {
			holders[plan.Items[i].fromKey] = append(holders[plan.Items[i].fromKey], i)
			used[strings.ToLower(plan.Items[i].From)] = true
			used[strings.ToLower(plan.Items[i].To)] = true
		}
		current := make(map[int]string, len(f.items)) // name on disk right now
		const (
			waiting = iota
			visiting
			done
		)
		state := make(map[int]int, len(f.items))
		for _, i := range f.items {
			current[i] = plan.Items[i].From
		}
		emit := func(i int) {
			item := &plan.Items[i]
			ops = append(ops, Op{Dir: f.dir, From: current[i], To: item.To, Item: i,
				SameFile: item.fromKey == item.toKey && current[i] == item.From})
			state[i] = done
		}
		// blocker returns an item that still has the name item i wants, or
		// -1 when the name is free. An item has left its name once it is
		// renamed or moved aside.
		blocker := func(i int) int {
			for _, j := range holders[plan.Items[i].toKey] {
				if j != i && state[j] != done && current[j] == plan.Items[j].From {
					return j
				}
			}
			return -1
		}
		for _, start := range f.items {
			if state[start] != waiting {
				continue
			}
			// Walk towards the free end of the chain, then rename backwards.
			stack := []int{start}
			state[start] = visiting
			for len(stack) > 0 {
				i := stack[len(stack)-1]
				if b := blocker(i); b >= 0 {
					if state[b] == waiting {
						state[b] = visiting
						stack = append(stack, b)
						continue
					}
					// A cycle: move the blocker aside, then look again.
					temps++
					temp := tempName(temps)
					for used[temp] {
						temps++
						temp = tempName(temps)
					}
					ops = append(ops, Op{Dir: f.dir, From: current[b], To: temp, Item: b})
					current[b] = temp
					continue
				}
				emit(i)
				stack = stack[:len(stack)-1]
			}
		}
	}
	return ops
}

// pathDepth counts the folders in a path, so that a root ("/", `C:\`, a
// share) is shallower than the folders in it.
func pathDepth(dir string) int {
	return len(strings.FieldsFunc(dir, func(r rune) bool { return r == '/' || r == '\\' }))
}
