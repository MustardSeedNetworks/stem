// SPDX-License-Identifier: BUSL-1.1

package api

// One start time for a campaign, kept by the daemon, so no browser has to be
// open when it comes. A start that is missed stays missed: a test that runs at
// another hour than the one agreed on loads a link nobody expects it to.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

const (
	// scheduleTick is how often the start times are looked at. The clock is
	// read each time, so one that is set is followed.
	scheduleTick = time.Second

	// startGrace is how late a campaign may still start, for a daemon that was
	// restarting or a test that was about to end.
	startGrace = time.Minute

	// lateStart is more than two looks take. A start later than that is logged.
	lateStart = 3 * scheduleTick

	// maxStartAhead is how far away a start time can be.
	maxStartAhead = 365 * 24 * time.Hour

	// The scheduler cannot tell these apart: all it sees is that the time has
	// passed without a look at it.
	reasonNotRunning = "Stem was not running at the start time, or the computer slept or its clock was changed"
)

var errTooManyScheduled = apierr.New(apierr.Conflict,
	fmt.Sprintf("There are already %d campaigns waiting to start, the most Stem keeps.", campaign.MaxScheduled),
	"Cancel one that is no longer needed, then plan this one again.")

// campaignStart is when a campaign asked for by startAt starts: then, or now
// for the zero time.
func (s *Server) campaignStart(startAt time.Time, by requester) (time.Time, error) {
	now := time.Now()
	if startAt.IsZero() {
		return now, nil
	}
	if !startAt.After(now) || startAt.After(now.Add(maxStartAhead)) {
		return time.Time{}, apierr.Invalid("startAt", "The start time must be in the future, within a year.",
			"Choose a later time, or leave it out to start now.")
	}
	if by.token.ID != "" {
		if left, err := s.apiTokens.Left(by.token.ID); err == nil && left > 0 && now.Add(left).Before(startAt) {
			return time.Time{}, apierr.Invalid("startAt", "This API token expires before the start time.",
				"Choose an earlier time, or a token that lasts longer: a campaign ends with its token.")
		}
	}
	return startAt.Local(), nil
}

// scheduleCampaign keeps c until its start time.
func (s *Server) scheduleCampaign(c campaign.Campaign) (campaign.Campaign, error) {
	s.campaignMu.Lock() // two requests at once must not both take the last place
	defer s.campaignMu.Unlock()
	waiting := 0
	for _, summary := range s.campaigns.List() {
		if summary.Status == campaign.Scheduled {
			waiting++
		}
	}
	if waiting >= campaign.MaxScheduled {
		return campaign.Campaign{}, errTooManyScheduled
	}
	c.Status = campaign.Scheduled
	if err := s.campaigns.Put(c); err != nil {
		return campaign.Campaign{}, storageError(err, "The campaign")
	}
	logging.Info("Campaign scheduled", "event", "campaign.scheduled", "campaignId", c.ID, "startAt", c.StartAt,
		"devices", len(c.Devices), "user", c.StartedBy, "tokenId", c.APITokenID)
	return c, nil
}

// cancelCampaign ends the campaign, whether it runs or waits for its time. It
// returns false for one that is over.
func (s *Server) cancelCampaign(ctx context.Context, id string) (bool, error) {
	if s.endCampaign(ctx, id, errCampaignCancelled) {
		return true, nil
	}
	if ended, err := s.cancelScheduled(id); ended || err != nil {
		return ended, err
	}
	// It may have started between the two.
	return s.endCampaign(ctx, id, errCampaignCancelled), nil
}

// cancelScheduled ends a campaign whose time has not come. It returns false for
// any other.
func (s *Server) cancelScheduled(id string) (bool, error) {
	s.campaignMu.Lock()
	defer s.campaignMu.Unlock()
	c, err := s.campaigns.Get(id)
	if err != nil || c.Status != campaign.Scheduled {
		return false, nil
	}
	if err = s.cancelLocked(c, errCampaignCancelled.end.message); err != nil {
		return false, err
	}
	return true, nil
}

// cancelPlanned ends every campaign that waits for its time and that match
// picks. The error is the first that could not be ended.
func (s *Server) cancelPlanned(reason string, match func(campaign.Summary) bool) error {
	s.campaignMu.Lock()
	defer s.campaignMu.Unlock()
	var failed error
	for _, summary := range s.campaigns.List() {
		if summary.Status != campaign.Scheduled || !match(summary) {
			continue
		}
		if c, err := s.campaigns.Get(summary.ID); err == nil {
			failed = cmp.Or(failed, s.cancelLocked(c, reason))
		}
	}
	return failed
}

// cancelLocked ends c. If its end cannot be stored it stays scheduled, and the
// error says so: it would start after a restart.
func (s *Server) cancelLocked(c campaign.Campaign, reason string) error {
	if err := s.closeScheduled(c, campaign.Cancelled, reason); err != nil {
		_ = s.campaigns.Put(c)
		return storageError(err, "The cancellation")
	}
	return nil
}

func (s *Server) closeScheduled(c campaign.Campaign, status campaign.Status, reason string) error {
	c = c.Clone() // the caller may have to put it back
	c.End(status, reason, time.Now())
	if err := s.campaigns.Put(c); err != nil {
		logging.Error("the campaign could not be saved",
			"event", "campaign.save_failed", "campaignId", c.ID, "error", err)
		return err
	}
	level := logging.Info
	if status == campaign.Missed {
		level = logging.Warn
	}
	level("Campaign ended before it started", "event", "campaign.ended", "campaignId", c.ID,
		"status", string(status), "startAt", c.StartAt, "reason", reason)
	return nil
}

// runCampaignScheduler starts the scheduled campaigns until ctx ends.
func (s *Server) runCampaignScheduler(ctx context.Context) {
	ticker := time.NewTicker(scheduleTick)
	defer ticker.Stop()
	for {
		s.startDueCampaigns(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// startDueCampaigns starts what is due at now, the earliest first. One that
// cannot start yet is tried again until startGrace has passed.
func (s *Server) startDueCampaigns(now time.Time) {
	campaigns := s.campaigns.List()
	slices.SortStableFunc(campaigns, func(a, b campaign.Summary) int { return a.StartAt.Compare(b.StartAt) })
	for _, summary := range campaigns {
		if summary.Status == campaign.Scheduled && !summary.StartAt.After(now) {
			s.startDueCampaign(summary.ID, now)
		}
	}
}

func (s *Server) startDueCampaign(id string, now time.Time) {
	s.campaignMu.Lock()
	defer s.campaignMu.Unlock()
	c, err := s.campaigns.Get(id)
	if err != nil || c.Status != campaign.Scheduled {
		return // cancelled or deleted since it was listed
	}
	// The reason it has while it waits is why it could not start so far.
	reason, late := cmp.Or(c.Reason, reasonNotRunning), now.Sub(c.StartAt)
	if late >= startGrace {
		_ = s.closeScheduled(c, campaign.Missed, reason) // logged; still too late after a restart
		return
	}
	if early, ended := errors.AsType[*earlyEndError](s.campaignTokenEnded(c.APITokenID)); ended {
		_ = s.closeScheduled(c, early.status, early.end.message) // logged; looked at again after a restart
		return
	}
	if _, err = s.startCampaign(c); err != nil {
		s.noteRefusal(c, refusalText(err))
		return
	}
	if late > lateStart {
		logging.Warn("Campaign started late", "event", "campaign.started_late", "campaignId", id, "startAt", c.StartAt,
			"late", late.Round(time.Second).String(), "reason", reason)
	}
}

// noteRefusal keeps why c could not start yet, so that a restart does not lose
// it. The same reason is not written again at every look.
func (s *Server) noteRefusal(c campaign.Campaign, reason string) {
	if c.Reason == reason {
		return
	}
	c.Reason = reason
	if err := s.campaigns.Put(c); err != nil {
		logging.Error("the campaign could not be saved",
			"event", "campaign.save_failed", "campaignId", c.ID, "error", err)
	}
}
