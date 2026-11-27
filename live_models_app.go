package main

import (
	"context"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/cloudai"
)

// LiveModelsView is what the Argus Mobile-style model picker reads from Go.
type LiveModelsView struct {
	Members   []cloudai.LiveMember `json:"members"`
	Pick      string               `json:"pick"`
	Effort    string               `json:"effort"`
	Recent    []string             `json:"recent"`
	Down      []string             `json:"down"`
	SignedIn  bool                 `json:"signed_in"`
	Mode      string               `json:"mode"` // cloud | custom
	UpdatedAt int64                `json:"updated_at,omitempty"`
	Error     string               `json:"error,omitempty"`
}

func (a *App) buildLiveModelsView(members []cloudai.LiveMember, at time.Time, fetchErr error) LiveModelsView {
	v := LiveModelsView{
		Members: members,
		Down:    cloudai.DownModelKeys(),
		Mode:    cloudai.ModeCloud,
	}
	if v.Members == nil {
		v.Members = []cloudai.LiveMember{}
	}
	if v.Down == nil {
		v.Down = []string{}
	}
	if !at.IsZero() {
		v.UpdatedAt = at.UnixMilli()
	}
	if cloudModels != nil {
		ch := cloudModels.Choice()
		v.Mode = ch.Mode
		v.Pick = ch.ModelPick
		v.Effort = ch.ModelEffort
		v.Recent = ch.ModelRecent
	}
	if v.Recent == nil {
		v.Recent = []string{}
	}
	if a.cloud != nil {
		a.cloud.mu.Lock()
		v.SignedIn = a.cloud.user != nil
		a.cloud.mu.Unlock()
	}
	if fetchErr != nil && len(v.Members) == 0 {
		v.Error = fetchErr.Error()
	}
	return v
}

// LiveModels returns the gateway's live healthy models (GET /v1/models/live, plan-filtered),
// plus the current manual pick, effort, recent picks, and down flags.
func (a *App) LiveModels(force bool) LiveModelsView {
	a.waitReady()
	if cloudModels == nil || cloudModels.GW == nil {
		return a.buildLiveModelsView(nil, time.Time{}, nil)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	members, at, err := cloudai.RefreshLiveModels(ctx, cloudModels.GW, force)
	return a.buildLiveModelsView(members, at, err)
}

// SetModelPick chooses a gateway model ("provider/model") or Auto ("") and optional effort ("low"|"medium"|"high").
func (a *App) SetModelPick(key, effort string) LiveModelsView {
	a.waitReady()
	key = strings.TrimSpace(key)
	effort = strings.TrimSpace(effort)
	if cloudModels != nil {
		_ = cloudModels.Update(func(c *cloudai.Choice) {
			c.Mode = cloudai.ModeCloud
			c.SetModelPick(key, effort)
		})
		a.emitModel()
	}
	members, at := cloudai.CachedLiveModels()
	return a.buildLiveModelsView(members, at, nil)
}
