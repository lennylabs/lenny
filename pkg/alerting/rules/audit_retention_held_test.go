// SPDX-License-Identifier: MIT

package rules_test

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/lennylabs/lenny/pkg/alerting/evaluator"
	"github.com/lennylabs/lenny/pkg/alerting/inproceval"
	"github.com/lennylabs/lenny/pkg/alerting/rules"
)

// TestAuditRetentionHeldFiresOnAGaugeAboveZeroPastItsThreshold evaluates the
// bundled AuditRetentionHeld rule against an in-process registry holding the
// lenny_audit_retention_held_rows gauge. A gauge above zero leaves the rule
// pending until it has stayed above zero for 24 hours, then fires it; a
// gauge set back to zero resolves it; a gauge that stays at zero never makes
// it pending.
//
// spec: §16.5 (Alerting Rules and SLOs), §16.4 (Logging)
func TestAuditRetentionHeldFiresOnAGaugeAboveZeroPastItsThreshold(t *testing.T) {
	var rule rules.Rule
	for _, r := range rules.Catalog() {
		if r.Name == "AuditRetentionHeld" {
			rule = r
		}
	}
	if rule.Name == "" {
		t.Fatal("the catalog has no AuditRetentionHeld rule")
	}
	if rule.For != 24*time.Hour || rule.Severity != rules.SeverityWarning {
		t.Fatalf("AuditRetentionHeld for %v severity %q, want 24h warning", rule.For, rule.Severity)
	}

	reg := prometheus.NewRegistry()
	held := prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "lenny_audit_retention_held_rows", Help: "test"}, []string{"tenant_id"})
	reg.MustRegister(held)
	ev := evaluator.New([]rules.Rule{rule}, inproceval.New(reg), evaluator.Options{})
	ctx := context.Background()
	base := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)

	held.WithLabelValues("acme").Set(0)
	ev.Tick(ctx, base)
	if s, _ := ev.State(rule.Name); s != evaluator.StateInactive {
		t.Fatalf("gauge at zero: state %q, want inactive", s)
	}

	held.WithLabelValues("acme").Set(2)
	ev.Tick(ctx, base.Add(time.Hour))
	ev.Tick(ctx, base.Add(24*time.Hour))
	if s, _ := ev.State(rule.Name); s != evaluator.StatePending {
		t.Fatalf("gauge above zero for 23h: state %q, want pending", s)
	}
	ev.Tick(ctx, base.Add(25*time.Hour))
	if s, _ := ev.State(rule.Name); s != evaluator.StateFiring {
		t.Fatalf("gauge above zero for 24h: state %q, want firing", s)
	}

	held.WithLabelValues("acme").Set(0)
	ev.Tick(ctx, base.Add(26*time.Hour))
	if s, _ := ev.State(rule.Name); s != evaluator.StateInactive {
		t.Fatalf("gauge back at zero: state %q, want inactive", s)
	}
}
