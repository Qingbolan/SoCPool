package quota

import (
	"testing"
	"time"
)

func TestMultiDomainAtomicityAndPacing(t *testing.T) {
	now := time.Unix(0, 0)
	l := New([]Domain{{ID: "project", RPS: 4, MaxInflight: 2}, {ID: "key", RPS: 4, MaxInflight: 1}})
	if e := l.Reserve("a", []string{"project", "key"}, 0, now); e != nil {
		t.Fatal(e)
	}
	l.Start("a", now)
	if e := l.Reserve("b", []string{"project", "key"}, 0, now.Add(time.Second)); e == nil {
		t.Fatal("concurrency exceeded")
	}
	if l.domains["project"].inflight != 1 {
		t.Fatal("failed reservation partially deducted")
	}
	l.Release("a")
	l.Release("a")
	if ok, _ := l.Eligible([]string{"project"}, 0, now.Add(249*time.Millisecond)); ok {
		t.Fatal("pacing violated")
	}
	if e := l.Reserve("b", []string{"project", "key"}, 0, now.Add(time.Second)); e != nil {
		t.Fatal(e)
	}
	l.Start("b", now.Add(time.Second))
	l.Release("b")
	if ok, _ := l.Eligible([]string{"project"}, 0, now.Add(time.Second)); ok {
		t.Fatal("late wake accumulated credit")
	}
}
func TestTokenBudgetUnknownAndConservativeRetention(t *testing.T) {
	now := time.Unix(0, 0)
	l := New([]Domain{{ID: "g", RPS: 100, MaxInflight: 10, TokenLimit: 100, WindowSeconds: 60}})
	if l.Reserve("unknown", []string{"g"}, 0, now) == nil {
		t.Fatal("unknown upper bound accepted")
	}
	if e := l.Reserve("a", []string{"g"}, 70, now); e != nil {
		t.Fatal(e)
	}
	if l.Reserve("b", []string{"g"}, 40, now) == nil {
		t.Fatal("reserved tokens ignored")
	}
	l.Start("a", now)
	l.Release("a")
	if l.Reserve("b", []string{"g"}, 40, now.Add(time.Second)) == nil {
		t.Fatal("settled tokens prematurely refunded")
	}
	if e := l.Reserve("b", []string{"g"}, 40, now.Add(time.Minute)); e != nil {
		t.Fatal(e)
	}
}
func TestWindowCooldownAndRestore(t *testing.T) {
	now := time.Now()
	l := New([]Domain{{ID: "g", RPS: 16, MaxInflight: 1, WindowSeconds: 1, WindowStarts: 2}})
	l.Restore("g", now, 0, true)
	if ok, _ := l.Eligible([]string{"g"}, 0, now.Add(time.Second)); ok {
		t.Fatal("unknown inflight hold lost")
	}
	l.ReleaseHold("g")
	l.Cooldown("g", now.Add(2*time.Second))
	if ok, _ := l.Eligible([]string{"g"}, 0, now.Add(time.Second)); ok {
		t.Fatal("cooldown ignored")
	}
	l.Freeze("g", "unclassified")
	if ok, _ := l.Eligible([]string{"g"}, 0, now.Add(time.Hour)); ok {
		t.Fatal("frozen domain resumed automatically")
	}
	l.Resume("g")
	if ok, why := l.Eligible([]string{"g"}, 0, now.Add(time.Hour)); !ok {
		t.Fatal(why)
	}
}

func TestRollingSecondRestoredStarts(t *testing.T) {
	start := time.Unix(100, 0)
	l := New([]Domain{{ID: "key", RPS: 4, RollingSecond: true, MaxInflight: 4}})
	for i := 0; i < 4; i++ {
		l.Restore("key", start.Add(time.Duration(i)*time.Millisecond*50), 0, false)
	}
	if ok, _ := l.Eligible([]string{"key"}, 0, start.Add(999*time.Millisecond)); ok {
		t.Fatal("early refund after restart")
	}
	if ok, _ := l.Eligible([]string{"key"}, 0, start.Add(time.Second)); !ok {
		t.Fatal("first slot did not reopen")
	}
	l.Restore("key", start.Add(time.Second), 0, false)
	if ok, _ := l.Eligible([]string{"key"}, 0, start.Add(1049*time.Millisecond)); ok {
		t.Fatal("refunded more than one slot")
	}
}

func TestMinuteProtectionPreservesFourStartsPerSecond(t *testing.T) {
	t0 := time.Unix(300, 0)
	l := New([]Domain{{ID: "a", RPS: 4, RollingSecond: true, MaxInflight: 4, WindowSeconds: 60, WindowStarts: 200}})
	for i := 0; i < 200; i++ {
		at := t0.Add(time.Duration(i/4) * time.Second)
		if ok, why := l.Eligible([]string{"a"}, 0, at); !ok {
			t.Fatal(i, why)
		}
		l.Restore("a", at, 0, false)
	}
	if ok, why := l.Eligible([]string{"a"}, 0, t0.Add(59*time.Second)); ok || why != "window" {
		t.Fatal(ok, why)
	}
	if ok, why := l.Eligible([]string{"a"}, 0, t0.Add(time.Minute)); !ok {
		t.Fatal(why)
	}
}
