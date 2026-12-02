package main

// 0.30: models are local only. Every model call goes through the user's own providers and keys
// (~/.argus/config.json and the keystore), with Argus as one default provider (an sk-argus- key
// from the gateway's admin › API keys). The Argus account stays for sign-in, sync, the plan badge
// and weather: cloudGateway is that account's gateway client. Argus Cloud mode (blaze-auto as the
// app's backend) and its Cloud/Custom choice were removed.

import (
	"context"
	"github.com/lacksonkapapahue/argus-desktop/internal/persona"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/cloudai"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// cloudGateway is the Argus account's gateway (plan badge, usage, weather).
var cloudGateway *cloudai.Gateway

func (a *App) startCloudModels() {
	choice := cloudai.LoadChoice(config.Dir(), true)
	gw := cloudai.NewGateway(cloudai.BaseFrom(choice.GatewayURL), a.argusToken)
	gw.Device = cloudai.DeviceID(config.Dir())
	cloudGateway = gw
	// the shared persona, cached on disk and refreshed at most daily
	persona.Load(config.Dir())
	go func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			_ = persona.Refresh(ctx, config.Dir(), nil)
			cancel()
			time.Sleep(6 * time.Hour)
		}
	}()
}

// CloudPrewarm is kept for the frontend; with no cloud models there is nothing to warm.
func (a *App) CloudPrewarm() bool { return false }

// argusToken is the signed-in Argus account's session token ("" when signed out).
func (a *App) argusToken() string {
	if a.cloud == nil || a.cloud.sec == nil {
		return ""
	}
	t, _ := a.cloud.sec.Get(sessionKey)
	return strings.TrimSpace(t)
}

// cloudModelsOn is always false since 0.30: models are the user's own providers.
func cloudModelsOn() bool { return false }

// CloudStatus asks Argus Cloud whether this account can use it (signed out, waiting list…).
func (a *App) CloudStatus() cloudai.Status {
	a.waitReady()
	if cloudGateway == nil {
		return cloudai.Status{Line: cloudai.SignedOut}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	return cloudGateway.Check(ctx)
}

var planMu sync.Mutex
var planVal string
var planAt time.Time

// AccountPlan is the signed-in account's plan for the badge under the avatar: basic, standard
// or pro, "" when signed out or Argus Cloud can't be reached. Cached for 10 minutes; force
// asks again (after an upgrade).
func (a *App) AccountPlan(force bool) string {
	planMu.Lock()
	if !force && !planAt.IsZero() && time.Since(planAt) < 10*time.Minute {
		defer planMu.Unlock()
		return planVal
	}
	planMu.Unlock()
	p := ""
	if cloudGateway != nil {
		p, _ = cloudGateway.Plan(context.Background())
	}
	planMu.Lock()
	planVal, planAt = p, time.Now()
	planMu.Unlock()
	return p
}

// firstNameLine tells the model the signed-in user's first name (the persona uses it only when
// the user greets first).
func (a *App) firstNameLine() string {
	if a.cloud == nil {
		return ""
	}
	a.cloud.mu.Lock()
	u := a.cloud.user
	a.cloud.mu.Unlock()
	if u == nil {
		return ""
	}
	f := strings.Fields(strings.TrimSpace(u.Name))
	if len(f) == 0 {
		return ""
	}
	return "\nUser's first name: " + f[0] + ".\n"
}
