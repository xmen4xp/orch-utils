// Copyright (C) 2025 Intel Corporation
// SPDX-FileCopyrightText: 2025 Intel Corporation
//
// SPDX-License-Identifier: Apache-2.0

package echoserver

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestCoalescerRunsOnceForABurst(t *testing.T) {
	var runs atomic.Int32
	c := &coalescer{delay: 50 * time.Millisecond, fn: func() { runs.Add(1) }}

	for i := 0; i < 100; i++ {
		c.trigger()
	}
	time.Sleep(200 * time.Millisecond)

	if got := runs.Load(); got != 1 {
		t.Fatalf("a burst of triggers ran fn %d times, want 1", got)
	}
}

func TestCoalescerRunsAgainForTriggersAfterTheRun(t *testing.T) {
	var runs atomic.Int32
	c := &coalescer{delay: 20 * time.Millisecond, fn: func() { runs.Add(1) }}

	c.trigger()
	time.Sleep(100 * time.Millisecond)
	c.trigger()
	time.Sleep(100 * time.Millisecond)

	if got := runs.Load(); got != 2 {
		t.Fatalf("triggers in two bursts ran fn %d times, want 2", got)
	}
}

func TestCoalescerRunSeesWorkDoneBeforeTheTrigger(t *testing.T) {
	var state, seen atomic.Int32
	c := &coalescer{delay: 30 * time.Millisecond, fn: func() { seen.Store(state.Load()) }}

	state.Store(1)
	c.trigger()
	state.Store(2)
	c.trigger()
	time.Sleep(150 * time.Millisecond)

	if got := seen.Load(); got != 2 {
		t.Fatalf("the run saw state %d, want the latest (2)", got)
	}
}
