// Copyright (C) 2025 Intel Corporation
// SPDX-FileCopyrightText: 2025 Intel Corporation
//
// SPDX-License-Identifier: Apache-2.0

package controllers_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"nexus-api-gw/controllers"
	"nexus-api-gw/pkg/model"

	"github.com/vmware-tanzu/graph-framework-for-microservices/nexus/nexus"
)

const processTestCRD = "processtests.process.example.com"

func processTestAnnotations(t *testing.T, methods nexus.HTTPMethodsResponses) map[string]string {
	t.Helper()
	b, err := json.Marshal(model.NexusAnnotation{
		Name:            "processtests.ProcessTest",
		NexusRestAPIGen: nexus.RestAPISpec{Uris: []nexus.RestURIs{{Uri: "/v1/processtests", Methods: methods}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{"nexus": string(b)}
}

// restarts runs ProcessAnnotation and returns how many echo server restarts it asked for.
func restarts(t *testing.T, annotations map[string]string, eventType model.EventType, specUnchanged bool) int {
	t.Helper()
	r := &controllers.CustomResourceDefinitionReconciler{StopCh: make(chan struct{}, 10)}
	if err := r.ProcessAnnotation(processTestCRD, annotations, eventType, specUnchanged); err != nil {
		t.Fatal(err)
	}
loop:
	for {
		select {
		case <-model.RestURIChan:
		case <-model.CrdTypeChan:
		default:
			break loop
		}
	}
	return len(r.StopCh)
}

func TestProcessAnnotationRestartsOnlyWhenTheCRDChanged(t *testing.T) {
	t.Cleanup(func() { restarts(t, nil, model.Delete, false) })
	getOnly := nexus.HTTPMethodsResponses{http.MethodGet: nexus.DefaultHTTPGETResponses}
	getPut := nexus.HTTPMethodsResponses{
		http.MethodGet: nexus.DefaultHTTPGETResponses,
		http.MethodPut: nexus.DefaultHTTPPUTResponses,
	}

	steps := []struct {
		name          string
		methods       nexus.HTTPMethodsResponses
		specUnchanged bool
		want          int
	}{
		{"first time the CRD is seen", getOnly, true, 1},
		{"identical CRD re-delivered (resync or relist)", getOnly, true, 0},
		{"identical annotation but the CRD spec changed", getOnly, false, 1},
		{"identical CRD re-delivered again", getOnly, true, 0},
		{"REST URI methods changed", getPut, true, 1},
		{"identical CRD re-delivered after the change", getPut, true, 0},
	}
	for _, step := range steps {
		if got := restarts(t, processTestAnnotations(t, step.methods), model.Upsert, step.specUnchanged); got != step.want {
			t.Fatalf("%s: %d restarts requested, want %d", step.name, got, step.want)
		}
	}

	if got := restarts(t, nil, model.Delete, true); got != 1 {
		t.Fatalf("delete: %d restarts requested, want 1", got)
	}
}

// The child and link URIs are derived from maps. If they came out in a different order each time, an
// unchanged CRD would look changed and restart the echo server on every resync.
func TestProcessAnnotationIsStableForCRDsWithManyChildrenAndLinks(t *testing.T) {
	t.Cleanup(func() { restarts(t, nil, model.Delete, false) })
	children := map[string]model.NodeHelperChild{}
	links := map[string]model.NodeHelperChild{}
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		children["child"+name+".x.example.com"] = model.NodeHelperChild{FieldName: "child" + name, IsNamed: true}
		links["link"+name+".x.example.com"] = model.NodeHelperChild{FieldName: "link" + name}
	}
	b, err := json.Marshal(model.NexusAnnotation{
		Name:     "processtests.ProcessTest",
		Children: children,
		Links:    links,
		NexusRestAPIGen: nexus.RestAPISpec{Uris: []nexus.RestURIs{{
			Uri:     "/v1/processtests",
			Methods: nexus.HTTPMethodsResponses{http.MethodGet: nexus.DefaultHTTPGETResponses},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	annotations := map[string]string{"nexus": string(b)}

	if got := restarts(t, annotations, model.Upsert, true); got != 1 {
		t.Fatalf("first time: %d restarts requested, want 1", got)
	}
	for i := 0; i < 50; i++ {
		if got := restarts(t, annotations, model.Upsert, true); got != 0 {
			t.Fatalf("delivery %d of the identical CRD requested %d restarts, want 0", i, got)
		}
	}
}
