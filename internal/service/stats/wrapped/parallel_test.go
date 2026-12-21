package wrapped

import (
	"testing"
	"time"
)

func TestParallelReportsProgress(t *testing.T) {
	ready := make(chan struct{})
	resume := make(chan struct{})
	var stages []string
	var counts []int
	var received int
	parallelReports(func(done, total int, stage string) {
		if total != 4 {
			t.Errorf("total = %d", total)
		}
		stages = append(stages, stage)
		counts = append(counts, done)
	}, func(section string, data any) {
		if section != "service" || data != 42 {
			t.Errorf("bad preview %s %v", section, data)
		}
		received++
	}, 1, 4, func(p Progress, publish Preview) {
		p.start(1, 4, "crew")
		close(ready)
		<-resume
		publish("service", 42)
		p.start(2, 4, "deaths")
	}, func(p Progress) {
		<-ready
		p.start(3, 4, "awards")
		close(resume)
	})
	if received != 1 {
		t.Errorf("received %d previews", received)
	}
	if len(stages) != 3 || stages[0] != "crew" || stages[1] != "awards" || stages[2] != "deaths" ||
		counts[0] != 1 || counts[1] != 1 || counts[2] < 2 || counts[2] > 3 {
		t.Fatalf("unexpected progress %v %v", stages, counts)
	}
}

func TestParallelReportsWaitsOnPanic(t *testing.T) {
	finished := false
	defer func() {
		if recover() != "failed" || !finished {
			t.Fatal("expected worker panic after both workers finished")
		}
	}()
	parallelReports(nil, nil, 0, 2, func(Progress, Preview) { panic("failed") }, func(Progress) { finished = true })
}

func TestRemoteDossierCacheRecovery(t *testing.T) {
	const year = -42
	now := time.Now()
	entry := cachedPlayerWrapped{missingRemote: true, expiresAt: now.Add(time.Minute)}
	set := func(v cachedErroBundle) {
		erroCacheMu.Lock()
		defer erroCacheMu.Unlock()
		erroCache[year] = v
	}
	defer func() { erroCacheMu.Lock(); delete(erroCache, year); erroCacheMu.Unlock() }()
	set(cachedErroBundle{retryAfter: now.Add(time.Second)})
	if !entry.valid(year, now) || entry.valid(year, now.Add(time.Second)) {
		t.Fatal("retry boundary")
	}
	set(cachedErroBundle{bundle: &ErroYearBundle{}})
	if entry.valid(year, now) {
		t.Fatal("missing data concealed a recovered bundle")
	}
}

func TestExpandPortraitRounds(t *testing.T) {
	rows := expandPortraitRounds([]portraitRounds{
		{Rounds: []int32{1, 2}, Yr: 2025, CharKey: "alpha", Job: "Doctor"},
		{Rounds: []int32{3}, Yr: 2026, CharKey: "alpha", Job: "Assistant"},
	})
	if len(rows) != 3 || rows[1].RootID != 2 || rows[1].Yr != 2025 || rows[2].Job != "Assistant" || len(expandPortraitRounds(nil)) != 0 {
		t.Fatal(rows)
	}
}
