package main

import "time"

// 0.25.1: you and a bot's own computer. Which bot a computer belongs to, whether that bot is driving
// it right now, and who has control, so the Terminal's desktop can say "Vega is working here ·
// Take over" instead of letting your clicks fight the bot's.

// TermOwnerResp is what the desktop view shows above a computer.
type TermOwnerResp struct {
	InstanceID string `json:"instance_id"`
	Owner      string `json:"owner,omitempty"`
	OwnerName  string `json:"owner_name,omitempty"`
	OwnerColor string `json:"owner_color,omitempty"`
	Busy       bool   `json:"busy"`       // the bot has a run going
	Driving    bool   `json:"driving"`    // and used this desktop in the last minute
	TakenOver  bool   `json:"taken_over"` // you have control; the bot waits
	Stopped    bool   `json:"stopped"`    // Stop was pressed here; it stays still until the bot gets a new message
}

// TermOwnerState reports who a computer belongs to and who is in control of it.
func (a *App) TermOwnerState(instanceID string) TermOwnerResp {
	r := TermOwnerResp{InstanceID: instanceID}
	inst, ok := a.termReadInstanceMeta(instanceID)
	if !ok || inst.Owner == "" {
		return r
	}
	r.Owner, r.OwnerName, r.OwnerColor = inst.Owner, inst.OwnerName, inst.OwnerColor
	if b, _, ok := botFind(inst.Owner); ok {
		r.OwnerName, r.OwnerColor = b.Name, b.Color // a renamed or recoloured bot
	}
	r.Busy = botIsRunning(inst.Owner)
	cuStateMu.Lock()
	r.TakenOver = cuTaken[instanceID]
	ts := cuActive[instanceID]
	cuStateMu.Unlock()
	r.Driving = r.Busy && ts > 0 && time.Now().UnixMilli()-ts < 60_000
	cuHalt.Lock()
	r.Stopped = cuHalt.insts[instanceID]
	cuHalt.Unlock()
	return r
}

// botReleaseComputer: a computer that outlives its bot (you chose to keep it) becomes an ordinary
// instance of yours: no owner, nothing waiting on it.
func (a *App) botReleaseComputer(instID string) {
	inst, ok := a.termReadInstanceMeta(instID)
	if !ok {
		return
	}
	inst.Owner, inst.OwnerName, inst.OwnerColor = "", "", ""
	_ = a.termWriteInstanceMeta(inst)
	a.botForgetComputer(instID)
}

// botForgetComputer drops a computer's control state (taken over, stopped, active).
func (a *App) botForgetComputer(instID string) {
	cuStateMu.Lock()
	delete(cuTaken, instID)
	if ch, ok := cuWaitCh[instID]; ok {
		close(ch)
		delete(cuWaitCh, instID)
	}
	delete(cuActive, instID)
	cuStateMu.Unlock()
	cuHaltClearInstance(instID)
}
