// Package timer 实现「工作 → 过渡 → 休息」的纯状态机。
//
// 这个包刻意不依赖 Wails、不依赖任何 UI，只做三件事：
//  1. 记住当前在哪个阶段、还剩多久；
//  2. 被 Step() 推着往前走，跨过阶段边界时吐出 Event；
//  3. 对外提供快照 State()。
//
// 好处是可以拿一个假时钟把整轮节奏跑一遍做单测（见 timer_test.go），
// 而不必真的等 45 分钟。
//
// 所有倒计时都用**绝对时刻**（deadline）表示，而不是「剩余秒数 -= 1」：
// 系统睡眠、卡顿、被调度器拖延之后，只要拿 now 和 deadline 一减，
// 立刻就是正确的剩余时间，并且能一次性把跨过的阶段全部补出来。
package timer

import (
	"math"
	"sync"
	"time"
)

// Phase 是当前所处的阶段。
type Phase = string

const (
	// PhaseIdle 空闲：还没开始，或已经手动停止。
	PhaseIdle Phase = "idle"
	// PhaseWorking 工作倒计时中。
	PhaseWorking Phase = "working"
	// PhasePrompt 工作时间到了，正在弹提示框等用户选择（过渡时间在倒数）。
	PhasePrompt Phase = "prompt"
	// PhaseTransition 用户点了「我知道了」，提示框收掉，但过渡时间还在倒数，
	// 到点仍然强制休息。
	PhaseTransition Phase = "transition"
	// PhaseResting 休息中，遮罩已经铺满屏幕。
	PhaseResting Phase = "resting"
	// PhaseRestDone 休息结束，等人点「继续工作」或「继续休息」。
	PhaseRestDone Phase = "restDone"
)

// EventKind 是状态机吐出来的事件类型，服务层据此弹窗、铺遮罩、放提示音。
type EventKind = string

const (
	// EventWorkFinished 工作结束，该弹「该休息了」的提示框了。
	EventWorkFinished EventKind = "work-finished"
	// EventRestStarted 休息开始，该给每块屏幕铺遮罩了。
	EventRestStarted EventKind = "rest-started"
	// EventRestFinished 休息结束，该提示用户决定下一步了。
	EventRestFinished EventKind = "rest-finished"
)

// Event 是一次阶段切换。
type Event struct {
	Kind EventKind `json:"kind"`
	// State 是切换**之后**的状态，方便服务层直接拿来用。
	State State `json:"state"`
}

// Settings 是一轮节奏的三个时长。
type Settings struct {
	// Work 工作多久后提醒。
	Work time.Duration
	// Rest 强制休息多久。
	Rest time.Duration
	// Transition 提醒后留给用户收尾的时间；为 0 时提醒即休息。
	Transition time.Duration
}

// State 是某一时刻的快照。
//
// 字段都带 json tag，前端直接拿这个结构渲染，不需要再做换算。
type State struct {
	// Phase 当前阶段，取值见上面的 PhaseXxx 常量。
	Phase Phase `json:"phase"`
	// Remaining 当前阶段还剩多少秒（向上取整，所以倒计时不会提前跳到 0）。
	Remaining int `json:"remaining"`
	// Total 当前阶段一开始的总秒数，用来画进度环。
	//
	// 它记录的是「进入这个阶段时锁定的时长」，所以运行中改设置不会让进度环突然跳一下。
	Total int `json:"total"`
	// WorkSeconds / RestSeconds / TransitionSeconds 是当前配置，单位秒。
	WorkSeconds       int `json:"workSeconds"`
	RestSeconds       int `json:"restSeconds"`
	TransitionSeconds int `json:"transitionSeconds"`
	// Round 第几轮（从 1 开始）。
	Round int `json:"round"`
	// RestCount 一共完成过几次休息。
	RestCount int `json:"restCount"`
}

// Option 是 New 的可选参数。
type Option func(*Engine)

// WithClock 注入一个取当前时间的函数，单测里用假时钟。
func WithClock(now func() time.Time) Option {
	return func(e *Engine) {
		if now != nil {
			e.now = now
		}
	}
}

// Engine 是状态机本体。
//
// 并发约定：所有导出方法都会加锁，可以在任意 goroutine 里调用；
// 内部一律以 Locked 结尾的方法表示「调用方已经持锁」。
type Engine struct {
	mu       sync.Mutex
	now      func() time.Time // 取当前时间，默认 time.Now
	settings Settings

	phase Phase
	// deadline 当前阶段的截止时刻；PhaseIdle / PhaseRestDone 时为零值。
	deadline time.Time
	// total 进入当前阶段时锁定的时长，用来算进度环。
	total time.Duration
	// round 轮次，Start 之后从 1 开始。
	round int
	// rests 已完成的休息次数。
	rests int
}

// New 创建一个空闲状态的状态机。
func New(settings Settings, opts ...Option) *Engine {
	e := &Engine{
		now:      time.Now,
		settings: settings,
		phase:    PhaseIdle,
	}
	for _, opt := range opts {
		opt(e)
	}
	return e
}

// SetSettings 更新配置。
//
// 只影响**下一次**进入某个阶段时的时长：正在跑的倒计时不会被改动，
// 否则用户一改设置，进度环和剩余时间就会莫名其妙地跳一下。
func (e *Engine) SetSettings(settings Settings) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.settings = settings
}

// Start 开始一轮工作倒计时（从空闲或任意阶段都可以调用）。
func (e *Engine) Start() {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.phase = PhaseWorking
	e.total = e.settings.Work
	e.deadline = wallClock(e.now().Add(e.settings.Work))
	if e.round == 0 {
		e.round = 1
	}
}

// Acknowledge 用户点了提示框上的「我知道了」。
//
// 只是把阶段从 prompt 挪到 transition，**不动 deadline**——
// 过渡倒计时本来就是从「工作结束那一刻」开始算的。
// 返回 false 表示当前不在 prompt 阶段（比如用户连点两下）。
func (e *Engine) Acknowledge() bool {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.phase != PhasePrompt {
		return false
	}
	e.phase = PhaseTransition
	e.total = e.settings.Transition
	return true
}

// RestNow 立即进入休息（提示框上的「立即休息」，或主界面上的「立即休息」）。
func (e *Engine) RestNow() bool {
	e.mu.Lock()
	defer e.mu.Unlock()

	switch e.phase {
	case PhaseWorking, PhasePrompt, PhaseTransition, PhaseRestDone:
		e.beginRestLocked()
		return true
	default:
		return false
	}
}

// FinishRest 结束休息。
//
// 两个阶段都接受：
//   - resting：用户在休息中途按了「提前结束休息」；
//   - restDone：休息自然结束，用户点了「继续工作」。
func (e *Engine) FinishRest() bool {
	e.mu.Lock()
	defer e.mu.Unlock()

	switch e.phase {
	case PhaseResting:
		// 提前结束也要记一次完成的休息，否则统计里会少。
		e.rests++
		e.phase = PhaseWorking
		e.round++
		e.total = e.settings.Work
		e.deadline = wallClock(e.now().Add(e.settings.Work))
		return true
	case PhaseRestDone:
		e.phase = PhaseWorking
		e.round++
		e.total = e.settings.Work
		e.deadline = wallClock(e.now().Add(e.settings.Work))
		return true
	default:
		return false
	}
}

// ExtendRest 在休息阶段追加时长（「继续休息 5 分钟」）。
//
// resting：在原截止时刻上顺延，进度环的总时长也一起增加，
// 这样进度条不会突然从「快满了」跳回「刚过半」。
// restDone：重新开一段休息，总量就是追加的时长。
func (e *Engine) ExtendRest(extra time.Duration) bool {
	if extra <= 0 {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	switch e.phase {
	case PhaseResting:
		e.deadline = e.deadline.Add(extra)
		e.total += extra
		return true
	case PhaseRestDone:
		e.phase = PhaseResting
		e.total = extra
		e.deadline = wallClock(e.now().Add(extra))
		return true
	default:
		return false
	}
}

// Stop 回到空闲状态（用户点了「停止」）。
func (e *Engine) Stop() {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.phase = PhaseIdle
	e.deadline = time.Time{}
	e.total = 0
}

// Step 推进状态机，返回这一段时间里跨过的所有阶段。
//
// 用循环而不是「只判断一次」，是因为睡眠/休眠醒来后可能一次跨过好几个阶段
// （比如工作结束 → 过渡结束 → 休息开始）。把这些事件按顺序一次性吐出来，
// 服务层就能按顺序补上对应的界面动作。
func (e *Engine) Step() []Event {
	e.mu.Lock()
	defer e.mu.Unlock()

	var events []Event
	for {
		if e.phase == PhaseIdle || e.phase == PhaseRestDone {
			return events
		}
		now := e.now()
		if now.Before(e.deadline) {
			return events
		}

		switch e.phase {
		case PhaseWorking:
			// 工作结束：进入提示阶段，开始倒计时过渡时间。
			e.phase = PhasePrompt
			e.total = e.settings.Transition
			e.deadline = wallClock(e.deadline.Add(e.settings.Transition))
			events = append(events, e.eventLocked(EventWorkFinished))
			if e.settings.Transition <= 0 {
				// 过渡时间为 0：不弹提示框，直接强制休息。
				e.beginRestLocked()
				events = append(events, e.eventLocked(EventRestStarted))
			}
		case PhasePrompt, PhaseTransition:
			// 过渡时间到了，不管用户点没点过「我知道了」，都强制休息。
			e.beginRestLocked()
			events = append(events, e.eventLocked(EventRestStarted))
		case PhaseResting:
			// 休息结束，停在 restDone 等用户决定下一步。
			e.rests++
			e.phase = PhaseRestDone
			e.deadline = time.Time{}
			e.total = 0
			events = append(events, e.eventLocked(EventRestFinished))
			return events
		default:
			return events
		}
	}
}

// State 返回当前快照。
func (e *Engine) State() State {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.stateLocked()
}

// stateLocked 组装快照，调用方需持锁。
func (e *Engine) stateLocked() State {
	s := State{
		Phase:             e.phase,
		WorkSeconds:       int(e.settings.Work / time.Second),
		RestSeconds:       int(e.settings.Rest / time.Second),
		TransitionSeconds: int(e.settings.Transition / time.Second),
		Round:             e.round,
		RestCount:         e.rests,
	}
	if s.Round == 0 {
		s.Round = 1
	}
	if !e.deadline.IsZero() {
		remaining := e.deadline.Sub(e.now())
		if remaining < 0 {
			remaining = 0
		}
		// 向上取整：剩 0.4 秒时显示 1 秒，倒计时不会提前变 0。
		s.Remaining = int(math.Ceil(remaining.Seconds()))
	}
	s.Total = int(e.total / time.Second)
	return s
}

// eventLocked 生成一个事件，调用方需持锁。
func (e *Engine) eventLocked(kind EventKind) Event {
	return Event{Kind: kind, State: e.stateLocked()}
}

// beginRestLocked 进入休息阶段，调用方需持锁。
func (e *Engine) beginRestLocked() {
	e.phase = PhaseResting
	e.total = e.settings.Rest
	e.deadline = wallClock(e.now().Add(e.settings.Rest))
}

// wallClock 去掉时间值里的单调时钟读数。
//
// time.Now() 返回的 Time 同时带「墙钟时间」和「单调时钟读数」，
// 两者相减时优先用单调读数——而单调读数不会跟着系统睡眠走，
// 结果就是合盖一晚再打开，倒计时还停在睡前的值。
// Round(0) 正好把单调读数去掉，之后所有减法都只按墙钟算。
func wallClock(t time.Time) time.Time {
	return t.Round(0)
}
