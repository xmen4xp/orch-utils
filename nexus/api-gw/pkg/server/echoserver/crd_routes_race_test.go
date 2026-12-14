// Copyright (C) 2025 Intel Corporation
// SPDX-FileCopyrightText: 2025 Intel Corporation
//
// SPDX-License-Identifier: Apache-2.0

package echoserver

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"nexus-api-gw/pkg/config"
	"nexus-api-gw/pkg/model"

	"github.com/labstack/echo/v4"
	"github.com/vmware-tanzu/graph-framework-for-microservices/nexus/nexus"
)

const raceIterations = 300

// putURIs returns REST URIs with a PUT method, so that the PATCH alias is derived from it.
func putURIs(crdType string) []nexus.RestURIs {
	return []nexus.RestURIs{{
		Uri: "/v1/" + crdType + "/{" + crdType + "}",
		Methods: map[nexus.HTTPMethod]nexus.HTTPCodesResponse{
			http.MethodGet: nexus.DefaultHTTPGETResponses,
			http.MethodPut: nexus.DefaultHTTPPUTResponses,
		},
	}}
}

// drainModelChans keeps the buffered notification channels from filling up while the test hammers
// the model writers, as NodeUpdateNotifications does in production.
func drainModelChans(t *testing.T) {
	t.Helper()
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		for {
			select {
			case <-done:
				return
			case <-model.RestURIChan:
			case <-model.CrdTypeChan:
			}
		}
	}()
	t.Cleanup(func() {
		close(done)
		<-finished
	})
}

func newTestEchoServer() *EchoServer {
	return NewEchoServer(&config.Config{}, nil, nil)
}

func cleanupCRDTypes(t *testing.T, crdTypes ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, crdType := range crdTypes {
			model.ConstructMapCRDTypeToRestUris(model.Delete, crdType, nexus.RestAPISpec{})
		}
	})
}

// run starts n goroutines running fn(i) and returns a function that waits for all of them.
func run(n int, fn func(i int)) func() {
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			fn(i)
		}(i)
	}
	return wg.Wait
}

// Each replaying goroutine gets its own EchoServer: echo's router is not safe for concurrent
// registration, and in production only one InitEcho replays at a time.
//
// A CRD reconcile writes model.CrdTypeToRestUris (ConstructMapCRDTypeToRestUris) while an echo
// server restart replays it (ReplayNexusCRDRoutes). Without a snapshot this crashes with
// "fatal error: concurrent map iteration and map write", the api-gw crash seen on hd-ai.
func TestReplayNexusCRDRoutesConcurrentWithConstructMap(t *testing.T) {
	drainModelChans(t)
	crdTypes := make([]string, 0, 8)
	for i := 0; i < 8; i++ {
		crdTypes = append(crdTypes, fmt.Sprintf("widgets%d.race.example.com", i))
	}
	cleanupCRDTypes(t, crdTypes...)
	for _, crdType := range crdTypes {
		model.ConstructMapCRDTypeToRestUris(model.Upsert, crdType, nexus.RestAPISpec{Uris: putURIs(crdType)})
	}

	waitWriters := run(4, func(w int) {
		for i := 0; i < raceIterations; i++ {
			crdType := fmt.Sprintf("churn%d-%d.race.example.com", w, i%5)
			model.ConstructMapCRDTypeToRestUris(model.Upsert, crdType, nexus.RestAPISpec{Uris: putURIs(crdType)})
			model.ConstructMapCRDTypeToRestUris(model.Delete, crdType, nexus.RestAPISpec{})
		}
	})
	waitReaders := run(2, func(int) {
		s := newTestEchoServer()
		for i := 0; i < raceIterations/10; i++ {
			s.ReplayNexusCRDRoutes()
		}
	})
	waitWriters()
	waitReaders()
}

// ReplayNexusCRDRoutes used to add the PATCH alias to the Methods map that is shared with the
// model cache, racing with every other reader of that cache (the readiness check, the openapi
// builder) and with NodeUpdateNotifications, which did the same.
func TestReplayNexusCRDRoutesDoesNotMutateSharedMethods(t *testing.T) {
	drainModelChans(t)
	crdType := "gadgets.race.example.com"
	cleanupCRDTypes(t, crdType)
	model.ConstructMapCRDTypeToRestUris(model.Upsert, crdType, nexus.RestAPISpec{Uris: putURIs(crdType)})

	waitReplay := run(2, func(int) {
		s := newTestEchoServer()
		for i := 0; i < raceIterations/10; i++ {
			s.ReplayNexusCRDRoutes()
		}
	})
	waitReaders := run(4, func(int) {
		for i := 0; i < raceIterations; i++ {
			for _, uris := range model.GetAllCrdTypeToRestUris() {
				for _, u := range uris {
					for range u.Methods {
					}
				}
			}
		}
	})
	waitReplay()
	waitReaders()
}

// DebugAllHandler JSON-encodes the model maps; encoding must not walk the live maps.
func TestDebugAllHandlerConcurrentWithModelWriters(t *testing.T) {
	drainModelChans(t)
	prevCfg := config.Cfg
	config.Cfg = &config.Config{}
	t.Cleanup(func() { config.Cfg = prevCfg })
	e := echo.New()

	waitWriters := run(4, func(w int) {
		for i := 0; i < raceIterations; i++ {
			crdType := fmt.Sprintf("debug%d-%d.race.example.com", w, i%5)
			model.ConstructMapCRDTypeToRestUris(model.Upsert, crdType, nexus.RestAPISpec{Uris: putURIs(crdType)})
			model.ConstructMapCRDTypeToNode(model.Upsert, crdType, crdType, nil, nil, nil, false, "", false)
			model.ConstructMapURIToURIInfo(model.Upsert, map[string]model.RestURIInfo{crdType: {}})
			model.ConstructMapCRDTypeToRestUris(model.Delete, crdType, nexus.RestAPISpec{})
			model.ConstructMapURIToURIInfo(model.Delete, map[string]model.RestURIInfo{crdType: {}})
		}
	})
	waitReaders := run(4, func(int) {
		for i := 0; i < raceIterations/10; i++ {
			rec := httptest.NewRecorder()
			c := e.NewContext(httptest.NewRequest(http.MethodGet, "/debug/all", nil), rec)
			if err := DebugAllHandler(c); err != nil {
				t.Errorf("DebugAllHandler: %v", err)
				return
			}
		}
	})
	waitWriters()
	waitReaders()

	t.Cleanup(func() {
		for w := 0; w < 4; w++ {
			for i := 0; i < 5; i++ {
				model.ConstructMapCRDTypeToRestUris(model.Delete, fmt.Sprintf("debug%d-%d.race.example.com", w, i), nexus.RestAPISpec{})
			}
		}
	})
}

func TestCoalesceStopSignalsAbsorbsABurst(t *testing.T) {
	stopCh := make(chan struct{})
	const senders = 50
	sent := run(senders, func(int) { stopCh <- struct{}{} })

	<-stopCh
	coalesceStopSignals(stopCh, 100*time.Millisecond, 5*time.Second)

	done := make(chan struct{})
	go func() { sent(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("coalesceStopSignals returned before absorbing the whole burst")
	}
}

func TestCoalesceStopSignalsReturnsAfterMaxDelayUnderAContinuousStream(t *testing.T) {
	stopCh := make(chan struct{})
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case stopCh <- struct{}{}:
				time.Sleep(5 * time.Millisecond)
			case <-stop:
				return
			}
		}
	}()

	start := time.Now()
	coalesceStopSignals(stopCh, time.Second, 150*time.Millisecond)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("took %s, want it capped by the 150ms max delay", elapsed)
	}
}

func TestCoalesceStopSignalsReturnsAfterQuietPeriod(t *testing.T) {
	start := time.Now()
	coalesceStopSignals(make(chan struct{}), 50*time.Millisecond, 5*time.Second)
	if elapsed := time.Since(start); elapsed < 50*time.Millisecond || elapsed > time.Second {
		t.Fatalf("took %s, want about the 50ms quiet period", elapsed)
	}
}
