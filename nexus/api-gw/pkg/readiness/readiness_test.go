// Copyright (C) 2025 Intel Corporation
// SPDX-FileCopyrightText: 2025 Intel Corporation
//
// SPDX-License-Identifier: Apache-2.0

package readiness_test

import (
	"context"
	"errors"

	"nexus-api-gw/pkg/readiness"

	ginkgo "github.com/onsi/ginkgo/v2"
	gomega "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Checker", func() {
	var (
		tracker *readiness.Tracker
		crds    []string
		listErr error
		routes  error
		checker func() error
	)

	ginkgo.BeforeEach(func() {
		tracker = readiness.NewTracker()
		crds = nil
		listErr = nil
		routes = nil
		check := readiness.Checker(tracker, []readiness.Source{{
			Kind: readiness.KindCRD,
			List: func(context.Context) ([]string, error) { return crds, listErr },
		}}, func() error { return routes })
		checker = func() error { return check(nil) }
	})

	ginkgo.It("is ready when nothing existed at startup", func() {
		gomega.Expect(checker()).To(gomega.Succeed())
	})

	ginkgo.It("is not ready while an existing object has not been reconciled", func() {
		crds = []string{"a", "b"}
		tracker.Reconciled(readiness.KindCRD, "a")
		err := checker()
		gomega.Expect(err).To(gomega.HaveOccurred())
		gomega.Expect(err.Error()).To(gomega.ContainSubstring(`"b"`))

		tracker.Reconciled(readiness.KindCRD, "b")
		gomega.Expect(checker()).To(gomega.Succeed())
	})

	ginkgo.It("does not count a reconcile of another kind", func() {
		crds = []string{"a"}
		tracker.Reconciled(readiness.KindDatamodel, "a")
		gomega.Expect(checker()).To(gomega.HaveOccurred())
	})

	ginkgo.It("is not ready while a source cannot be listed, such as a cache that has not started", func() {
		listErr = errors.New("the cache is not started")
		err := checker()
		gomega.Expect(err).To(gomega.MatchError(gomega.ContainSubstring("the cache is not started")))
	})

	ginkgo.It("is not ready until the routes are registered", func() {
		routes = errors.New("route GET /v1/x is not registered yet")
		gomega.Expect(checker()).To(gomega.MatchError(routes))
		routes = nil
		gomega.Expect(checker()).To(gomega.Succeed())
	})

	ginkgo.It("stays ready once ready", func() {
		gomega.Expect(checker()).To(gomega.Succeed())
		crds = []string{"new"}
		routes = errors.New("routes are being rebuilt")
		gomega.Expect(checker()).To(gomega.Succeed())
	})

	ginkgo.It("ignores reconciles recorded on a nil tracker", func() {
		var nilTracker *readiness.Tracker
		gomega.Expect(func() { nilTracker.Reconciled(readiness.KindCRD, "a") }).NotTo(gomega.Panic())
	})
})
