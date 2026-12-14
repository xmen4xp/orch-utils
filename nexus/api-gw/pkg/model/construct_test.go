// Copyright (C) 2025 Intel Corporation
// SPDX-FileCopyrightText: 2025 Intel Corporation
//
// SPDX-License-Identifier: Apache-2.0

package model_test

import (
	"net/http"

	"nexus-api-gw/pkg/model"

	ginkgo "github.com/onsi/ginkgo/v2"
	gomega "github.com/onsi/gomega"
	"github.com/vmware-tanzu/graph-framework-for-microservices/nexus/nexus"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

var _ = ginkgo.Describe("Construct tests", func() {
	ginkgo.It("should construct new datamodel (vmware-test.org)", func() {
		unstructuredObj := unstructured.Unstructured{
			Object: map[string]interface{}{
				"spec": map[string]interface{}{
					"title": "VMWare Datamodel",
				},
			},
		}

		model.ConstructDatamodel(model.Upsert, "vmware-test.org", &unstructuredObj)
		gomega.Expect(model.DatamodelToDatamodelInfo).To(gomega.HaveKey("vmware-test.org"))
	})

	ginkgo.It("should delete datamodel vmware-test.org", func() {
		unstructuredObj := unstructured.Unstructured{
			Object: map[string]interface{}{
				"spec": map[string]interface{}{
					"title": "VMWare Datamodel",
				},
			},
		}

		model.ConstructDatamodel(model.Delete, "vmware-test.org", &unstructuredObj)
		gomega.Expect(model.DatamodelToDatamodelInfo).ToNot(gomega.HaveKey("vmware-test.org"))
	})

	ginkgo.Context("PATCH alias of PUT", func() {
		const (
			crdType = "patchaliases.construct.test.com"
			patch   = nexus.HTTPMethod(http.MethodPatch)
		)

		newURIs := func() []nexus.RestURIs {
			return []nexus.RestURIs{{
				Uri: "/v1/patchaliases",
				Methods: nexus.HTTPMethodsResponses{
					http.MethodGet: nexus.DefaultHTTPGETResponses,
					http.MethodPut: nexus.DefaultHTTPPUTResponses,
				},
			}}
		}

		ginkgo.AfterEach(func() {
			model.ConstructMapCRDTypeToRestUris(model.Delete, crdType, nexus.RestAPISpec{})
		})

		ginkgo.It("WithPatchAlias adds PATCH to a copy and leaves its input untouched", func() {
			in := newURIs()
			out := model.WithPatchAlias(in)

			gomega.Expect(in[0].Methods).ToNot(gomega.HaveKey(patch))
			gomega.Expect(out[0].Methods).To(gomega.HaveKeyWithValue(patch, nexus.DefaultHTTPPUTResponses))
			gomega.Expect(out[0].Methods).To(gomega.HaveLen(3))
			gomega.Expect(model.WithPatchAlias(nil)).To(gomega.BeNil())
		})

		ginkgo.It("is stored in the cache and sent to the route notification, not added to the caller's map", func() {
			in := newURIs()
			model.ConstructMapCRDTypeToRestUris(model.Upsert, crdType, nexus.RestAPISpec{Uris: in})
			sent := <-model.RestURIChan

			gomega.Expect(in[0].Methods).ToNot(gomega.HaveKey(patch))
			cached, ok := model.GetRestUris(crdType)
			gomega.Expect(ok).To(gomega.BeTrue())
			gomega.Expect(cached[0].Methods).To(gomega.HaveKey(patch))
			gomega.Expect(sent.RestURIs[0].Methods).To(gomega.HaveKey(patch))
		})
	})
})
