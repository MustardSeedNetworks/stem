// SPDX-License-Identifier: BUSL-1.1

package modtypes

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// TagBytes is what a VLAN tag takes of each frame.
const TagBytes = 4

// The highest VLAN ID a frame can be on, and the highest priority.
const (
	MaxVLANID       = 4094
	MaxVLANPriority = 7
)

// VLAN is the tag that a test's frames carry. The zero value is none.
type VLAN struct {
	ID       uint16
	Priority uint8
	// Source is this computer's IPv4 address in the VLAN, for a port that has no
	// interface there.
	Source string
	// KeptByFarEnd says that the far end is known to send a tag back as it came. Without
	// that, a change says nothing of the path.
	KeptByFarEnd bool
	// Card is the port's card. It leaves the tags in the frames that the port receives: XDP
	// would not see them otherwise, so a test on a VLAN uses AF_PACKET where this is nil.
	// Without a tag it is asked only for restarts of the link.
	Card PortCard `json:"-"`
	// OnWait is told when a test begins and ends to wait for the port's link. It may be nil.
	OnWait func(waiting bool) `json:"-"`
	// FreeSources has the addresses that the run found free, so that each is asked for once
	// and not before each test. Nil asks each time.
	FreeSources map[string]bool `json:"-"`
}

// SourceIsFree reports whether the run already found that nothing uses the address.
func (v VLAN) SourceIsFree() bool { return v.FreeSources[v.sourceKey()] }

// SetSourceFree keeps that nothing uses the address.
func (v VLAN) SetSourceFree() {
	if v.FreeSources != nil {
		v.FreeSources[v.sourceKey()] = true
	}
}

func (v VLAN) sourceKey() string { return fmt.Sprintf("%d %s", v.ID, v.Source) }

// PortCard is what Stem changes of a port's card, and knows of it. Some cards restart their
// link when an XDP program comes or goes, or when they begin or stop to take VLAN tags out of
// the frames they receive.
type PortCard interface {
	// Keep stops the card from doing so until release.
	Keep(ctx context.Context, port string) (release func(), err error)
	// Restart runs change, and notes whether it restarted the link.
	Restart(port string, change func())
	// WaitForLink waits for a link that Stem restarted, and calls waits first if it has to.
	WaitForLink(ctx context.Context, port string, waits func()) error
	// LinkReturns is how much longer such a restart may keep the port from its network, 0
	// for not at all.
	LinkReturns(port string) time.Duration
}

// Tagged says whether there is a tag.
func (v VLAN) Tagged() bool { return v.ID != 0 }

// Bytes is what the tag takes of each frame.
func (v VLAN) Bytes() uint32 {
	if v.Tagged() {
		return TagBytes
	}
	return 0
}

// TaggedMix is mix with the untagged smallest and largest frame, 64 and 1518 bytes, made
// longer by the tag that a frame size counts.
func TaggedMix(mix []FrameMixEntry) []FrameMixEntry {
	tagged := slices.Clone(mix)
	for i := range tagged {
		if tagged[i].Size == 64 || tagged[i].Size == 1518 {
			tagged[i].Size += TagBytes
		}
	}
	return tagged
}

// Tag is a VLAN tag as a frame carried it.
type Tag struct {
	ID       uint16 `json:"id"`
	Priority uint8  `json:"priority"`
	// Service is a tag of the 802.1ad kind.
	Service bool `json:"service,omitempty"`
}

func (t Tag) String() string {
	kind := "VLAN"
	if t.Service {
		kind = "service VLAN"
	}
	return fmt.Sprintf("%s %d with priority %d", kind, t.ID, t.Priority)
}

// TagsSeen is what the tags of the frames that came back show.
type TagsSeen struct {
	Compared  uint64 // frames that came back, and were looked at
	Changed   uint64 // those with another tag than they were sent with, or none, or two
	ChangedTo *Tag   // the first one's; nil for none
	Inner     *Tag   // its second one; nil for none
}

// TagResult is what became of the tag on a test's frames. A frame that lost its tag
// or got another one still counts as received: that is no loss.
type TagResult struct {
	Sent     Tag    `json:"sent"`
	Compared uint64 `json:"compared"`
	Changed  uint64 `json:"changed"`
	// CameBack is the tag of the first frame that changed, absent when it had none.
	CameBack *Tag `json:"cameBack,omitempty"`
	// CameBackInner is that frame's second tag, absent when it had no more than one.
	CameBackInner *Tag `json:"cameBackInner,omitempty"`
	Limit         Mark `json:"limit"`
}

// TakeMark leaves the tag unjudged, if there is one.
func (t *TagResult) TakeMark(reason MarkReason) {
	if t != nil {
		t.Limit = Unjudged(reason)
	}
}

// WithTag adds what became of vlan's tag to the result. It never improves a verdict.
func (r *Result) WithTag(vlan VLAN, seen TagsSeen) *Result {
	if !vlan.Tagged() {
		return r
	}
	tag := TagResult{
		Sent:     Tag{ID: vlan.ID, Priority: vlan.Priority},
		Compared: seen.Compared, Changed: seen.Changed,
		CameBack: seen.ChangedTo, CameBackInner: seen.Inner,
	}
	switch {
	case seen.Compared == 0:
		tag.Limit = Unjudged(Unmeasured)
	case seen.Changed == 0:
		tag.Limit = Mark{State: Met}
	case vlan.KeptByFarEnd:
		tag.Limit = Mark{State: NotMet}
	default:
		tag.Limit = Unjudged(FarEndUnknown)
	}
	r.VLAN = &tag

	switch tag.Limit.State {
	case NotMet:
		if r.Verdict != VerdictError && r.Verdict != VerdictFail {
			r.Verdict, r.Reason = VerdictFail, tag.change()
		}
	case NotJudged:
		if r.Verdict == VerdictPass {
			r.Verdict, r.Reason = VerdictInconclusive, tag.change()
		}
	case Met:
	}
	return r
}

// CombineTags is what became of the tag over several measurements of one test, nil
// without any. The worst of them decides.
func CombineTags(tags ...*TagResult) *TagResult {
	worse := []MarkState{Met, NotJudged, NotMet}
	var all *TagResult
	for _, tag := range tags {
		if tag == nil {
			continue
		}
		if all == nil {
			all = &TagResult{Sent: tag.Sent}
		}
		if all.Changed == 0 {
			all.CameBack, all.CameBackInner = tag.CameBack, tag.CameBackInner
		}
		all.Compared += tag.Compared
		all.Changed += tag.Changed
		if slices.Index(worse, tag.Limit.State) > slices.Index(worse, all.Limit.State) {
			all.Limit = tag.Limit
		}
	}
	return all
}

// change says what happened to the tag, in words an operator can read.
func (t *TagResult) change() string {
	switch {
	case t.Compared == 0:
		return "no frame came back whose VLAN tag could be compared"
	case t.CameBack == nil:
		return fmt.Sprintf("%d of %d frames sent on %s came back without a VLAN tag",
			t.Changed, t.Compared, t.Sent)
	case t.CameBackInner != nil:
		return fmt.Sprintf("%d of %d frames sent on %s came back changed, the first with two tags: %s, then %s",
			t.Changed, t.Compared, t.Sent, t.CameBack, t.CameBackInner)
	default:
		return fmt.Sprintf("%d of %d frames sent on %s came back on %s",
			t.Changed, t.Compared, t.Sent, t.CameBack)
	}
}
