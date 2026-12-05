package timer

import (
	"testing"
	"time"
)

// fakeClock 是可以手动拨动的假时钟。
//
// 用它就能在毫秒内跑完一整轮「工作 45 分钟 → 过渡 5 分钟 → 休息 5 分钟」，
// 不必真的等 55 分钟。
type fakeClock struct {
	t time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{t: time.Date(2026, 1, 1, 9, 0, 0, 0, time.Local)}
}

func (c *fakeClock) Now() time.Time { return c.t }

func (c *fakeClock) Advance(d time.Duration) { c.t = c.t.Add(d) }

// newEngine 造一个「工作 45 分钟、休息 5 分钟」的引擎，过渡时长由调用方指定。
func newEngine(clock *fakeClock, transition time.Duration) *Engine {
	return New(Settings{
		Work:       45 * time.Minute,
		Rest:       5 * time.Minute,
		Transition: transition,
	}, WithClock(clock.Now))
}

// TestStartCountsDown 验证开始后倒计时按秒往下走。
func TestStartCountsDown(t *testing.T) {
	clock := newFakeClock()
	engine := newEngine(clock, 5*time.Minute)

	engine.Start()
	if s := engine.State(); s.Phase != PhaseWorking {
		t.Fatalf("开始后应为 working，得到 %q", s.Phase)
	}

	clock.Advance(10 * time.Minute)
	s := engine.State()
	if s.Remaining != 35*60 {
		t.Fatalf("过了 10 分钟应剩 35 分钟（2100 秒），得到 %d", s.Remaining)
	}
	if s.Total != 45*60 {
		t.Fatalf("总时长应为 2700 秒，得到 %d", s.Total)
	}
	if s.Round != 1 {
		t.Fatalf("第一轮 round 应为 1，得到 %d", s.Round)
	}
}

// TestWorkFinishedShowsPrompt 验证工作时间到点后进入提示阶段，并开始倒计时过渡时间。
func TestWorkFinishedShowsPrompt(t *testing.T) {
	clock := newFakeClock()
	engine := newEngine(clock, 5*time.Minute)
	engine.Start()

	clock.Advance(45 * time.Minute)
	events := engine.Step()
	if len(events) != 1 || events[0].Kind != EventWorkFinished {
		t.Fatalf("应只吐出一个 work-finished，得到 %+v", events)
	}

	s := engine.State()
	if s.Phase != PhasePrompt {
		t.Fatalf("应为 prompt，得到 %q", s.Phase)
	}
	if s.Remaining != 5*60 || s.Total != 5*60 {
		t.Fatalf("过渡阶段应剩 300/共 300 秒，得到 %d/%d", s.Remaining, s.Total)
	}
}

// TestAcknowledgeKeepsTransitionCountdown 验证点「我知道了」不重置过渡倒计时。
func TestAcknowledgeKeepsTransitionCountdown(t *testing.T) {
	clock := newFakeClock()
	engine := newEngine(clock, 5*time.Minute)
	engine.Start()

	clock.Advance(45 * time.Minute)
	engine.Step()

	clock.Advance(time.Minute)
	if !engine.Acknowledge() {
		t.Fatal("prompt 阶段点「我知道了」应返回 true")
	}
	if s := engine.State(); s.Phase != PhaseTransition {
		t.Fatalf("应为 transition，得到 %q", s.Phase)
	}

	clock.Advance(time.Minute)
	if s := engine.State(); s.Remaining != 3*60 {
		t.Fatalf("过渡走了 2 分钟应剩 3 分钟，得到 %d 秒", s.Remaining)
	}

	// 不在 prompt 阶段时再点一次不应生效。
	if engine.Acknowledge() {
		t.Fatal("transition 阶段再点「我知道了」应返回 false")
	}
}

// TestRestNowFromPrompt 验证提示框上的「立即休息」。
func TestRestNowFromPrompt(t *testing.T) {
	clock := newFakeClock()
	engine := newEngine(clock, 5*time.Minute)
	engine.Start()

	clock.Advance(45 * time.Minute)
	engine.Step()

	if !engine.RestNow() {
		t.Fatal("prompt 阶段 RestNow 应成功")
	}
	s := engine.State()
	if s.Phase != PhaseResting || s.Remaining != 5*60 {
		t.Fatalf("应立即进入 5 分钟休息，得到 %q / %d 秒", s.Phase, s.Remaining)
	}
}

// TestZeroTransitionForcesRest 验证过渡时间为 0 时，工作结束直接进休息。
func TestZeroTransitionForcesRest(t *testing.T) {
	clock := newFakeClock()
	engine := newEngine(clock, 0)
	engine.Start()

	clock.Advance(45 * time.Minute)
	events := engine.Step()
	if len(events) != 2 || events[0].Kind != EventWorkFinished || events[1].Kind != EventRestStarted {
		t.Fatalf("应吐出 work-finished + rest-started，得到 %+v", events)
	}
	if s := engine.State(); s.Phase != PhaseResting {
		t.Fatalf("应直接进入 resting，得到 %q", s.Phase)
	}
}

// TestFullCycle 验证一整轮：工作 → 提示 → 过渡结束强制休息 → 休息结束 → 继续工作。
func TestFullCycle(t *testing.T) {
	clock := newFakeClock()
	engine := newEngine(clock, 5*time.Minute)
	engine.Start()

	// 工作 45 分钟到点。
	clock.Advance(45 * time.Minute)
	engine.Step()

	// 过渡 5 分钟，自然结束 → 强制休息。
	clock.Advance(5 * time.Minute)
	events := engine.Step()
	if len(events) != 1 || events[0].Kind != EventRestStarted {
		t.Fatalf("过渡结束应只吐出 rest-started，得到 %+v", events)
	}

	// 休息 5 分钟到点。
	clock.Advance(5 * time.Minute)
	events = engine.Step()
	if len(events) != 1 || events[0].Kind != EventRestFinished {
		t.Fatalf("休息结束应只吐出 rest-finished，得到 %+v", events)
	}
	if s := engine.State(); s.Phase != PhaseRestDone || s.RestCount != 1 {
		t.Fatalf("应为 restDone 且完成 1 次休息，得到 %q / %d", s.Phase, s.RestCount)
	}

	// 点「继续工作」 → 下一轮。
	if !engine.FinishRest() {
		t.Fatal("restDone 阶段 FinishRest 应成功")
	}
	s := engine.State()
	if s.Phase != PhaseWorking || s.Round != 2 || s.Remaining != 45*60 {
		t.Fatalf("应进入第 2 轮工作，得到 %q round=%d remaining=%d", s.Phase, s.Round, s.Remaining)
	}
}

// TestStopResetsToIdle 验证停止后回到空闲、剩余时间清零。
func TestStopResetsToIdle(t *testing.T) {
	clock := newFakeClock()
	engine := newEngine(clock, 5*time.Minute)
	engine.Start()

	clock.Advance(10 * time.Minute)
	engine.Stop()

	s := engine.State()
	if s.Phase != PhaseIdle {
		t.Fatalf("应为 idle，得到 %q", s.Phase)
	}
	if s.Remaining != 0 || s.Total != 0 {
		t.Fatalf("空闲时剩余/总时长应为 0，得到 %d/%d", s.Remaining, s.Total)
	}
	// 空闲状态下 Step 不应有任何事件。
	if events := engine.Step(); len(events) != 0 {
		t.Fatalf("空闲时不应有事件，得到 %+v", events)
	}
}

// TestSleepCatchUp 验证合盖睡眠后能一次性补齐跨过的阶段。
func TestSleepCatchUp(t *testing.T) {
	clock := newFakeClock()
	engine := newEngine(clock, 5*time.Minute)
	engine.Start()

	// 一次跨过工作 + 过渡，直接睡到休息阶段里。
	clock.Advance(60 * time.Minute)
	events := engine.Step()
	if len(events) != 2 || events[0].Kind != EventWorkFinished || events[1].Kind != EventRestStarted {
		t.Fatalf("应补出 work-finished + rest-started，得到 %+v", events)
	}

	// 休息是从「处理事件的此刻」开始算的，所以还剩整整 5 分钟。
	s := engine.State()
	if s.Phase != PhaseResting || s.Remaining != 5*60 {
		t.Fatalf("应处于休息且剩 5 分钟，得到 %q / %d 秒", s.Phase, s.Remaining)
	}
}

// TestSetSettingsOnlyAffectsNextPhase 验证运行中改设置不会改动当前进度。
func TestSetSettingsOnlyAffectsNextPhase(t *testing.T) {
	clock := newFakeClock()
	engine := newEngine(clock, 5*time.Minute)
	engine.Start()

	clock.Advance(10 * time.Minute)
	engine.SetSettings(Settings{
		Work:       10 * time.Minute,
		Rest:       5 * time.Minute,
		Transition: 5 * time.Minute,
	})

	s := engine.State()
	// 已经走了 10 分钟，所以剩 35 分钟：改设置不该把这个数字从 35 分钟弹回 45 分钟。
	if s.Remaining != 35*60 {
		t.Fatalf("运行中的剩余时间不应被改变，得到 %d", s.Remaining)
	}
	if s.Total != 45*60 {
		t.Fatalf("进度环总时长不应被改变，得到 %d", s.Total)
	}
	if s.WorkSeconds != 10*60 {
		t.Fatalf("配置值应立即变成 600 秒，得到 %d", s.WorkSeconds)
	}
}
