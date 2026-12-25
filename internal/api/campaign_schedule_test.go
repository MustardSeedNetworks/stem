// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

func (b *campaignBench) bodyAt(t *testing.T, at time.Time) string {
	t.Helper()
	return strings.TrimSuffix(
		b.body(t, b.ids, throughputRun),
		"}",
	) + fmt.Sprintf(
		`,"startAt":%q}`,
		at.Format(time.RFC3339Nano),
	)
}

func (b *campaignBench) schedule(t *testing.T, at time.Time) campaign.Campaign {
	t.Helper()
	c := decoded[campaign.Campaign](t, deviceCall(
		t, b.s, b.token, http.MethodPost, campaignsPath, b.bodyAt(t, at)), http.StatusCreated)
	if c.Status != campaign.Scheduled || !c.StartedAt.IsZero() || !c.StartAt.Equal(at) {
		t.Fatalf("scheduled = %+v, want it to start at %v", c.Summary, at)
	}
	return c
}

const threeNotRun = "not_run inconclusive 0, not_run inconclusive 0, not_run inconclusive 0"

func TestAScheduledCampaignStartsAtItsTimeAndNotBefore(t *testing.T) {
	b := newCampaignBench(t)
	at := time.Now().Add(time.Hour).UTC()
	c := b.schedule(t, at)
	b.s.StartDueCampaignsForTest(at.Add(-time.Second))
	if got := b.get(t, c.ID); got.Status != campaign.Scheduled || len(b.lab.order()) != 0 {
		t.Fatalf("before its time: %s, sent %v", got.Status, b.lab.order())
	}
	b.s.StartDueCampaignsForTest(at)
	assertCampaign(t, b.ended(t, c.ID), campaign.Completed, modtypes.VerdictPass,
		"tested pass 1, tested pass 1, tested pass 1")
	b.s.StartDueCampaignsForTest(at.Add(time.Second))
	if sent := b.lab.order(); len(sent) != 6 {
		t.Errorf("it started twice: %v", sent)
	}
}

// Stem was off at the start time. The campaign is not run late.
func TestAMissedStartStaysMissed(t *testing.T) {
	b := newCampaignBench(t)
	at := time.Now().Add(time.Hour).UTC()
	c := b.schedule(t, at)
	if err := b.s.Shutdown(); err != nil {
		t.Fatal(err)
	}
	after := restart(t, b)
	if got := after.get(t, c.ID); got.Status != campaign.Scheduled {
		t.Fatalf("after a restart before its time: %s, want scheduled", got.Status)
	}
	after.s.StartDueCampaignsForTest(at.Add(time.Minute))
	got := after.get(t, c.ID)
	assertCampaign(t, got, campaign.Missed, modtypes.VerdictInconclusive, threeNotRun)
	if got.Why == nil || !got.Why.Is(i18n.CampaignStemWasOff) || got.Devices[0].Why == nil || len(b.lab.order()) != 0 {
		t.Errorf("reason %q, sent %v", got.Reason, b.lab.order())
	}
}

// Stem comes back within the minute: the campaign starts, and the log says that it
// was late. One that starts on time is not called late.
func TestAStartAfterAShortRestartIsLoggedAsLate(t *testing.T) {
	records := api.AuditRecords(t)
	b := newCampaignBench(t)
	at := time.Now().Add(time.Hour).UTC()
	for late, want := range map[time.Duration]int{time.Second: 0, 40 * time.Second: 1} {
		c, before := b.schedule(t, at), len(records("campaign.started_late"))
		b.s.StartDueCampaignsForTest(at.Add(late))
		if done := b.ended(t, c.ID); done.Status != campaign.Completed {
			t.Errorf("%v late: %s", late, done.Status)
		}
		if got := len(records("campaign.started_late")) - before; got != want {
			t.Errorf("%v late: logged %d times, want %d", late, got, want)
		}
	}
}

// Another test is running at the start time. If it ends within a minute the
// campaign starts, and otherwise it says what was in the way.
func TestAStartWhileAnotherCampaignRuns(t *testing.T) {
	logged := api.CaptureLogText(t)
	b := newCampaignBench(t)
	b.hold("192.0.2.1")
	running := b.start(t)
	<-b.lab.holding
	at := time.Now().Add(time.Hour).UTC()
	short, long := b.schedule(t, at), b.schedule(t, at.Add(-time.Second))
	b.s.StartDueCampaignsForTest(at)
	b.s.StartDueCampaignsForTest(at.Add(59500 * time.Millisecond))
	got := b.get(t, long.ID)
	assertCampaign(t, got, campaign.Missed, modtypes.VerdictInconclusive, threeNotRun)
	if !strings.Contains(got.Reason, "one after the other") {
		t.Errorf("reason = %q, want what was running", got.Reason)
	}
	b.hold("")
	cancel := deviceCall(t, b.s, b.token, http.MethodPost, campaignsPath+"/"+running.ID+"/cancel", "")
	if cancel.Code != http.StatusOK {
		t.Fatalf("cancel: %d: %s", cancel.Code, cancel.Body)
	}
	b.s.StartDueCampaignsForTest(at.Add(59800 * time.Millisecond))
	if done := b.ended(t, short.ID); done.Status != campaign.Completed {
		t.Errorf("the campaign that could start within its minute = %s %q", done.Status, done.Reason)
	}
	if text := logged(); !strings.Contains(text, "campaign.started_late") {
		t.Errorf("the late start is not in the log: %s", text)
	}
}

// What a start needs is looked at when it starts, not only when it is planned.
func TestAScheduledStartIsCheckedAgain(t *testing.T) {
	b := newCampaignBench(t)
	at := time.Now().Add(time.Hour).UTC()
	c := b.schedule(t, at)
	b.s.UseLicenseForTest(unlicensed(t))
	b.s.StartDueCampaignsForTest(at)
	b.s.StartDueCampaignsForTest(at.Add(time.Minute))
	got := b.get(t, c.ID)
	assertCampaign(t, got, campaign.Missed, modtypes.VerdictInconclusive, threeNotRun)
	if !strings.Contains(got.Reason, "Pro license") || len(b.lab.order()) != 0 {
		t.Errorf("reason %q, sent %v; want the refusal and nothing sent", got.Reason, b.lab.order())
	}
}

func TestAScheduledCampaignCanBeCancelledOrDeleted(t *testing.T) {
	b := newCampaignBench(t)
	at := time.Now().Add(time.Hour).UTC()
	cancelled, deleted := b.schedule(t, at), b.schedule(t, at)
	got := decoded[campaign.Campaign](t, deviceCall(
		t, b.s, b.token, http.MethodPost, campaignsPath+"/"+cancelled.ID+"/cancel", ""), http.StatusOK)
	assertCampaign(t, got, campaign.Cancelled, modtypes.VerdictInconclusive, threeNotRun)
	if w := deviceCall(
		t,
		b.s,
		b.token,
		http.MethodDelete,
		campaignsPath+"/"+deleted.ID,
		"",
	); w.Code != http.StatusNoContent {
		t.Errorf("delete: status %d: %s", w.Code, w.Body)
	}
	b.s.StartDueCampaignsForTest(at)
	if sent := b.lab.order(); len(sent) != 0 {
		t.Errorf("sent %v, want nothing", sent)
	}
}

func TestAScheduledCampaignEndsWithItsToken(t *testing.T) {
	b := newCampaignBench(t)
	secret, token := newToken(t, b.s, apitoken.Run)
	at := time.Now().Add(time.Hour).UTC()
	c := decoded[campaign.Campaign](t, withToken(
		t, b.s, secret, http.MethodPost, campaignsPath, b.bodyAt(t, at)), http.StatusCreated)
	if _, err := b.s.APITokensForTest().Revoke(token.ID); err != nil {
		t.Fatal(err)
	}
	b.s.StartDueCampaignsForTest(at)
	got := b.get(t, c.ID)
	assertCampaign(t, got, campaign.Cancelled, modtypes.VerdictInconclusive, threeNotRun)
	if !strings.Contains(got.Reason, "revoked") || len(b.lab.order()) != 0 {
		t.Errorf("SECURITY: reason %q, sent %v", got.Reason, b.lab.order())
	}
}

// A token that ran out before the start ends the campaign too.
func TestAScheduledCampaignEndsWithAnExpiredToken(t *testing.T) {
	b := newCampaignBench(t)
	expires := time.Now().Add(1500 * time.Millisecond)
	secret, _, err := b.s.APITokensForTest().Create("short", apitoken.Run, expires)
	if err != nil {
		t.Fatal(err)
	}
	at := expires.Add(-200 * time.Millisecond).UTC()
	c := decoded[campaign.Campaign](t, withToken(
		t, b.s, secret, http.MethodPost, campaignsPath, b.bodyAt(t, at)), http.StatusCreated)
	time.Sleep(time.Until(expires) + 50*time.Millisecond)
	b.s.StartDueCampaignsForTest(at)
	got := b.get(t, c.ID)
	assertCampaign(t, got, campaign.Cancelled, modtypes.VerdictInconclusive, threeNotRun)
	if !strings.Contains(got.Reason, "expired") || len(b.lab.order()) != 0 {
		t.Errorf("SECURITY: reason %q, sent %v", got.Reason, b.lab.order())
	}
}

// The clock is set forward past the start, or back after it.
func TestAScheduledStartWhenTheClockIsSet(t *testing.T) {
	b := newCampaignBench(t)
	at := time.Now().Add(time.Hour).UTC()
	c := b.schedule(t, at)
	b.s.StartDueCampaignsForTest(at.Add(-time.Second))
	b.s.StartDueCampaignsForTest(at.Add(2 * time.Hour))
	got := b.get(t, c.ID)
	assertCampaign(t, got, campaign.Missed, modtypes.VerdictInconclusive, threeNotRun)
	if !strings.Contains(got.Reason, "clock was changed") || len(b.lab.order()) != 0 {
		t.Errorf("set forward: reason %q, sent %v", got.Reason, b.lab.order())
	}
	c = b.schedule(t, at)
	b.s.StartDueCampaignsForTest(at)
	b.ended(t, c.ID)
	sent := len(b.lab.order())
	b.s.StartDueCampaignsForTest(at.Add(-time.Hour))
	b.s.StartDueCampaignsForTest(at)
	if again := len(b.lab.order()); again != sent {
		t.Errorf("set back: sent %d tests, then %d; want it started once", sent, again)
	}
}

// The line may be slower than when the campaign was planned.
func TestAScheduledStartChecksTheLineAgain(t *testing.T) {
	b := newCampaignBench(t)
	b.s.UseLineRateForTest(1e9)
	at := time.Now().Add(time.Hour).UTC()
	plan := `[{"testType":"y1564_config","config":{"y1564":{"cir":500,"frameSizes":[1518]}}}]`
	body := strings.TrimSuffix(b.body(t, b.ids, plan), "}") + fmt.Sprintf(`,"startAt":%q}`, at.Format(time.RFC3339Nano))
	c := decoded[campaign.Campaign](t, deviceCall(
		t, b.s, b.token, http.MethodPost, campaignsPath, body), http.StatusCreated)
	b.s.UseLineRateForTest(1e8)
	b.s.StartDueCampaignsForTest(at)
	b.s.StartDueCampaignsForTest(at.Add(time.Minute))
	got := b.get(t, c.ID)
	assertCampaign(t, got, campaign.Missed, modtypes.VerdictInconclusive, threeNotRun)
	if !strings.Contains(got.Reason, "100 Mbps link carries at most") || len(b.lab.order()) != 0 {
		t.Errorf("reason %q, sent %v", got.Reason, b.lab.order())
	}
}

// The packages set no data directory: Stem runs in it.
func TestAPlannedCampaignIsKeptWhereAPackagedStemRuns(t *testing.T) {
	b := newCampaignBench(t)
	dir := os.Getenv("STEM_DATA_DIR")
	if err := b.s.Shutdown(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STEM_DATA_DIR", "")
	t.Chdir(dir)
	b = restart(t, b)
	b.s.UseLicenseForTest(proLicense(t))
	b.s.UseDataplaneAvailabilityForTest(func() (bool, string) { return true, "" })
	b.s.UseLineRateForTest(1e9)
	c := decoded[campaign.Campaign](t, deviceCall(
		t, b.s, b.token, http.MethodPost, campaignsPath, b.bodyAt(t, time.Now().Add(time.Hour))), http.StatusCreated)
	if _, err := os.Stat(filepath.Join(dir, campaign.DirName, c.ID+".json")); err != nil {
		t.Error(err)
	}
	if err := b.s.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if got := restart(t, b).get(t, c.ID); got.Status != campaign.Scheduled || !got.StartAt.Equal(c.StartAt) {
		t.Errorf("after a restart = %s at %s, want it planned for %s", got.Status, got.StartAt, c.StartAt)
	}
}

func TestAStartTimeThatCannotBe(t *testing.T) {
	b := newCampaignBench(t)
	secret, _ := newToken(t, b.s, apitoken.Run) // lasts a day
	for name, w := range map[string]func() (int, string){
		"past": func() (int, string) {
			w := deviceCall(t, b.s, b.token, http.MethodPost, campaignsPath, b.bodyAt(t, time.Now().Add(-time.Minute)))
			return w.Code, w.Body.String()
		},
		"over a year away": func() (int, string) {
			w := deviceCall(t, b.s, b.token, http.MethodPost, campaignsPath, b.bodyAt(t, time.Now().AddDate(1, 0, 2)))
			return w.Code, w.Body.String()
		},
		"after its token": func() (int, string) {
			w := withToken(t, b.s, secret, http.MethodPost, campaignsPath, b.bodyAt(t, time.Now().Add(48*time.Hour)))
			return w.Code, w.Body.String()
		},
	} {
		code, body := w()
		var refusal struct{ Field string }
		if err := json.Unmarshal([]byte(body), &refusal); err != nil {
			t.Fatal(err)
		}
		if code != http.StatusBadRequest || refusal.Field != "startAt" {
			t.Errorf("%s: status %d: %s", name, code, body)
		}
	}
}

func TestTheNumberOfPlannedCampaignsIsBounded(t *testing.T) {
	b := newCampaignBench(t)
	at := time.Now().Add(time.Hour).UTC()
	c := b.schedule(t, at)
	for i := range campaign.MaxScheduled - 1 {
		c.ID = fmt.Sprint("P", i)
		if err := b.s.CampaignsForTest().Put(c); err != nil {
			t.Fatal(err)
		}
	}
	w := deviceCall(t, b.s, b.token, http.MethodPost, campaignsPath, b.bodyAt(t, at))
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "waiting to start") {
		t.Errorf("one more: status %d, want 409: %s", w.Code, w.Body)
	}
}

// The start time comes while a cancellation waits for the scheduler: the campaign
// that has just started is ended, not called over.
func TestACancelAtTheMomentOfTheStart(t *testing.T) {
	b := newCampaignBench(t)
	b.hold("192.0.2.1")
	c := b.schedule(t, time.Now().Add(time.Hour).UTC())
	answer := make(chan *httptest.ResponseRecorder, 1)
	if err := b.s.StartWhileForTest(c.ID, func() {
		go func() {
			answer <- deviceCall(t, b.s, b.token, http.MethodPost, campaignsPath+"/"+c.ID+"/cancel", "")
		}()
		time.Sleep(100 * time.Millisecond) // long enough to find nothing running
	}); err != nil {
		t.Fatal(err)
	}
	if got := decoded[campaign.Campaign](t, <-answer, http.StatusOK); got.Status != campaign.Cancelled {
		t.Errorf("cancelled = %s %q", got.Status, got.Reason)
	}
}

// The scheduler's last look comes while Stem stops. What it starts must not
// outlive the shutdown.
func TestACampaignStartedDuringTheShutdownIsEnded(t *testing.T) {
	b := newCampaignBench(t)
	b.hold("192.0.2.1")
	at := time.Now().Add(time.Hour).UTC()
	c := b.schedule(t, at)
	b.s.UseSchedulerForTest(t.Context(), at)
	if err := b.s.Shutdown(); err != nil {
		t.Fatal(err)
	}
	got, err := b.s.CampaignsForTest().Get(c.ID)
	if err != nil || got.Status != campaign.Interrupted {
		t.Errorf("after the shutdown: %s, %v; want interrupted", got.Status, err)
	}
}

// Stem was off at the start time and the token ran out meanwhile. The campaign
// was missed: the token had not stopped it.
func TestALateStartIsMissedWhateverBecameOfItsToken(t *testing.T) {
	b := newCampaignBench(t)
	secret, token := newToken(t, b.s, apitoken.Run)
	at := time.Now().Add(time.Hour).UTC()
	c := decoded[campaign.Campaign](t, withToken(
		t, b.s, secret, http.MethodPost, campaignsPath, b.bodyAt(t, at)), http.StatusCreated)
	if _, err := b.s.APITokensForTest().Revoke(token.ID); err != nil {
		t.Fatal(err)
	}
	b.s.StartDueCampaignsForTest(at.Add(3 * time.Hour))
	got := b.get(t, c.ID)
	assertCampaign(t, got, campaign.Missed, modtypes.VerdictInconclusive, threeNotRun)
	if !strings.Contains(got.Reason, "not running") {
		t.Errorf("reason = %q", got.Reason)
	}
}

// What kept a campaign from starting is known after a restart, and forgotten once
// it does start.
func TestWhyAStartWaitsSurvivesARestart(t *testing.T) {
	b := newCampaignBench(t)
	at := time.Now().Add(time.Hour).UTC()
	missed, started := b.schedule(t, at), b.schedule(t, at.Add(30*time.Second))
	b.s.UseLicenseForTest(unlicensed(t))
	b.s.StartDueCampaignsForTest(at.Add(30 * time.Second))
	if got := b.get(t, missed.ID); got.Status != campaign.Scheduled || !strings.Contains(got.Reason, "Pro license") {
		t.Errorf("while it waits: %s %q", got.Status, got.Reason)
	}
	if err := b.s.Shutdown(); err != nil {
		t.Fatal(err)
	}
	after := restart(t, b)
	b.lab.during = func() {
		if got, err := after.s.CampaignsForTest().Get(started.ID); err != nil || got.Reason != "" {
			t.Errorf("while it runs it still says %q, %v", got.Reason, err)
		}
	}
	after.s.UseLicenseForTest(proLicense(t))
	after.s.UseDataplaneAvailabilityForTest(func() (bool, string) { return true, "" })
	after.s.UseTestExecutorResolver(func(module string) (api.TestExecutorFactory, bool) {
		return func(string) (api.TestExecutor, error) { return b.lab.executor(module) }, true
	})
	after.s.StartDueCampaignsForTest(at.Add(time.Minute))
	if got := after.get(t, missed.ID); got.Status != campaign.Missed || !strings.Contains(got.Reason, "Pro license") {
		t.Errorf("missed: %s %q, want what was in the way", got.Status, got.Reason)
	}
	if got := after.ended(t, started.ID); got.Status != campaign.Completed || got.Reason != "" {
		t.Errorf("the one that could start: %s %q", got.Status, got.Reason)
	}
}

// Revoking a token ends what it planned at once, so that it takes no place from
// others.
func TestRevokingATokenEndsWhatItPlanned(t *testing.T) {
	b := newCampaignBench(t)
	secret, token := newToken(t, b.s, apitoken.Run)
	at := time.Now().Add(time.Hour).UTC()
	c := decoded[campaign.Campaign](t, withToken(
		t, b.s, secret, http.MethodPost, campaignsPath, b.bodyAt(t, at)), http.StatusCreated)
	other := b.schedule(t, at)
	if w := signedIn(t, b.s, b.token, http.MethodDelete, "/api/v1/tokens/"+token.ID); w.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d: %s", w.Code, w.Body)
	}
	got := b.get(t, c.ID)
	assertCampaign(t, got, campaign.Cancelled, modtypes.VerdictInconclusive, threeNotRun)
	if !strings.Contains(got.Reason, "revoked") {
		t.Errorf("reason = %q", got.Reason)
	}
	if got = b.get(t, other.ID); got.Status != campaign.Scheduled {
		t.Errorf("a campaign somebody else planned: %s", got.Status)
	}
}

// A stored plan is checked again at its start.
func TestAStoredPlanIsCheckedForTestsThatNeedPairing(t *testing.T) {
	b := newCampaignBench(t)
	at := time.Now().Add(time.Hour).UTC()
	c := b.schedule(t, at)
	c.Tests = campaign.Plan{RawMessage: json.RawMessage(`[{"testType":"rfc2889_broadcast"}]`)}
	if err := b.s.CampaignsForTest().Put(c); err != nil {
		t.Fatal(err)
	}
	b.s.StartDueCampaignsForTest(at)
	got := b.get(t, c.ID)
	if got.Status != campaign.Scheduled || !strings.Contains(got.Reason, "these devices are not paired") {
		t.Errorf("campaign = %s %q, want the refusal", got.Status, got.Reason)
	}
}
