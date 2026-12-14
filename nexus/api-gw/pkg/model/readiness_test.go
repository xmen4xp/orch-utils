// Copyright (C) 2025 Intel Corporation
// SPDX-FileCopyrightText: 2025 Intel Corporation
//
// SPDX-License-Identifier: Apache-2.0

package model_test

import (
	"nexus-api-gw/pkg/model"

	ginkgo "github.com/onsi/ginkgo/v2"
	gomega "github.com/onsi/gomega"
	"github.com/vmware-tanzu/graph-framework-for-microservices/nexus/nexus"
)

var _ = ginkgo.Describe("RoutesRegistered", func() {
	const (
		crdType = "readinesses.readiness.test.com"
		uri     = "/v1/readinesses/{readiness.Readiness}"
		extName = "readiness-ext"
		extURI  = "/v1/readiness-ext"
	)

	ginkgo.AfterEach(func() {
		model.ConstructMapCRDTypeToRestUris(model.Delete, crdType, nexus.RestAPISpec{})
		model.ConstructExtensionRestAPI(model.Delete, model.ExtensionRestAPISpec{Name: extName})
		model.GlobalRouteRegistry.UnregisterByCR(crdType, model.RouteSourceNexusCRD)
		model.GlobalRouteRegistry.UnregisterByCR(extName, model.RouteSourceExtensionRestAPI)
	})

	ginkgo.It("is satisfied when the model knows of no routes", func() {
		gomega.Expect(model.RoutesRegistered()).To(gomega.Succeed())
	})

	ginkgo.It("waits for every method of a Nexus CRD route to be registered", func() {
		model.ConstructMapCRDTypeToRestUris(model.Upsert, crdType, nexus.RestAPISpec{Uris: []nexus.RestURIs{{
			Uri: uri,
			Methods: nexus.HTTPMethodsResponses{
				nexus.HTTPMethod("GET"): nexus.DefaultHTTPGETResponses,
				nexus.HTTPMethod("PUT"): nexus.DefaultHTTPPUTResponses,
			},
		}}})
		owner := model.RouteOwner{Source: model.RouteSourceNexusCRD, CRName: crdType}

		err := model.RoutesRegistered()
		gomega.Expect(err).To(gomega.HaveOccurred())
		gomega.Expect(err.Error()).To(gomega.ContainSubstring(crdType))

		gomega.Expect(model.GlobalRouteRegistry.Register(uri, "GET", owner)).To(gomega.Succeed())
		gomega.Expect(model.RoutesRegistered()).To(gomega.HaveOccurred(), "PUT is still missing")

		gomega.Expect(model.GlobalRouteRegistry.Register(uri, "PUT", owner)).To(gomega.Succeed())
		gomega.Expect(model.RoutesRegistered()).To(gomega.HaveOccurred(), "the PATCH alias of PUT is still missing")

		gomega.Expect(model.GlobalRouteRegistry.Register(uri, "PATCH", owner)).To(gomega.Succeed())
		gomega.Expect(model.RoutesRegistered()).To(gomega.Succeed())
	})

	ginkgo.It("waits for an extension route, defaulting to all methods", func() {
		model.ConstructExtensionRestAPI(model.Upsert, model.ExtensionRestAPISpec{Name: extName, URI: extURI})
		owner := model.RouteOwner{Source: model.RouteSourceExtensionRestAPI, CRName: extName}

		err := model.RoutesRegistered()
		gomega.Expect(err).To(gomega.HaveOccurred())
		gomega.Expect(err.Error()).To(gomega.ContainSubstring(extName))

		for _, m := range []string{"GET", "PUT", "PATCH", "DELETE"} {
			gomega.Expect(model.RoutesRegistered()).To(gomega.HaveOccurred())
			gomega.Expect(model.GlobalRouteRegistry.Register(extURI, m, owner)).To(gomega.Succeed())
		}
		gomega.Expect(model.RoutesRegistered()).To(gomega.Succeed())
	})
})
