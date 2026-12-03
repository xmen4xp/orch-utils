// Copyright (C) 2025 Intel Corporation
// SPDX-FileCopyrightText: 2025 Intel Corporation
//
// SPDX-License-Identifier: Apache-2.0

// Package readiness decides when api-gw is ready to serve. It is ready once its controllers have
// reconciled every object that existed when it started (the CRDs, Datamodels and extension REST
// APIs its routes are derived from) and the routes derived from them are registered. Before that
// api-gw answers 404 for APIs it is about to serve, so a client that starts as soon as the pod is
// Ready, or waits for the Deployment to be Available, would race route registration.
package readiness

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/open-edge-platform/infra-core/inventory/v2/pkg/logging"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
)

var (
	log = logging.GetLogger("nexus-api-gw-readiness")

	// processStart is when this process started, to report how long readiness took.
	processStart = time.Now()
)

// logBlockedEvery is how often, at most, the check logs what is still blocking readiness.
const logBlockedEvery = 15 * time.Second

// Kinds of the objects whose initial reconcile gates readiness.
const (
	KindCRD                      = "CustomResourceDefinition"
	KindDatamodel                = "Datamodel"
	KindExtensionRestAPI         = "ExtensionRestAPI"
	KindExtensionRestAPIEndpoint = "ExtensionRestAPIEndpoint"
)

// listTimeout bounds one listing of a source, so a probe never hangs on a cache that is not
// serving yet.
const listTimeout = 5 * time.Second

// Tracker records which objects each controller has reconciled at least once. A nil *Tracker is
// valid and records nothing, so reconcilers need no guard when readiness is not wired.
type Tracker struct {
	mu   sync.Mutex
	seen map[string]map[string]struct{}
}

// NewTracker returns an empty Tracker.
func NewTracker() *Tracker {
	return &Tracker{seen: map[string]map[string]struct{}{}}
}

// Reconciled records that the controller for kind has finished reconciling name, including
// when the object turned out to be deleted: it will not be reconciled again at startup.
func (t *Tracker) Reconciled(kind, name string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.seen[kind] == nil {
		t.seen[kind] = map[string]struct{}{}
	}
	t.seen[kind][name] = struct{}{}
}

func (t *Tracker) hasReconciled(kind, name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, ok := t.seen[kind][name]
	return ok
}

// Source lists the names of the objects of one kind that exist right now, as seen by the
// controller's own cache.
type Source struct {
	Kind string
	List func(ctx context.Context) ([]string, error)
}

// Checker returns a readyz check that fails until every object each source lists has been
// reconciled and routes (if not nil) reports every route registered. Once it has passed it
// keeps passing: api-gw rebuilds its routes whenever a CRD changes, and a probe that flapped on
// each rebuild would take every replica out of rotation at once.
func Checker(t *Tracker, sources []Source, routes func() error) healthz.Checker {
	var (
		ready      atomic.Bool
		lastLogged atomic.Int64 // unix nanos of the last "blocked" log
	)
	return func(_ *http.Request) error {
		if ready.Load() {
			return nil
		}
		if err := check(t, sources, routes); err != nil {
			now := time.Now()
			if last := lastLogged.Load(); now.UnixNano()-last >= int64(logBlockedEvery) && lastLogged.CompareAndSwap(last, now.UnixNano()) {
				log.Info().Msgf("not ready after %s: %v", now.Sub(processStart).Round(time.Second), err)
			}
			return err
		}
		if ready.CompareAndSwap(false, true) {
			log.Info().Msgf("ready %s after process start", time.Since(processStart).Round(time.Millisecond))
		}
		return nil
	}
}

func check(t *Tracker, sources []Source, routes func() error) error {
	for _, s := range sources {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		names, err := s.List(ctx)
		cancel()
		if err != nil {
			return fmt.Errorf("listing %s: %w", s.Kind, err)
		}
		for _, name := range names {
			if !t.hasReconciled(s.Kind, name) {
				return fmt.Errorf("%s %q has not been reconciled yet", s.Kind, name)
			}
		}
	}
	if routes != nil {
		return routes()
	}
	return nil
}
