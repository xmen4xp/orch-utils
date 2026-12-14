// Copyright (C) 2025 Intel Corporation
// SPDX-FileCopyrightText: 2025 Intel Corporation
//
// SPDX-License-Identifier: Apache-2.0

package controllers

import (
	"net/http"
	"sort"

	"nexus-api-gw/pkg/model"

	"github.com/vmware-tanzu/graph-framework-for-microservices/nexus/nexus"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apimachinery/pkg/util/json"

	"github.com/open-edge-platform/infra-core/inventory/v2/pkg/logging"
)

var (
	appName = "nexus-api-gw-controllers"
	log     = logging.GetLogger(appName)
)

// ProcessAnnotation records the CRD's Nexus annotation in the model and restarts the echo server so its
// routes are rebuilt. specUnchanged says the CRD spec is identical to the one already cached. An upsert
// that changes neither the spec nor the annotation (an informer resync or relist re-delivers every CRD
// unchanged) is a no-op: restarting for it only drops every route and rebuilds them all.
func (r *CustomResourceDefinitionReconciler) ProcessAnnotation(crdType string,
	annotations map[string]string, eventType model.EventType, specUnchanged bool,
) error {
	n := model.NexusAnnotation{}

	if eventType != model.Delete {
		apiInfo, ok := annotations["nexus"]
		if !ok {
			return nil
		}

		// unmarshall to nexus annotation struct
		err := json.Unmarshal([]byte(apiInfo), &n)
		if err != nil {
			log.InfraErr(err).Msg("Error unmarshaling Nexus annotation")
			return err
		}
	}

	children := make(map[string]model.NodeHelperChild)
	if n.Children != nil {
		children = n.Children
	}

	links := make(map[string]model.NodeHelperChild)
	if n.Links != nil {
		links = n.Links
	}

	urisMap := make(map[string]model.RestURIInfo)

	// add child, link and status URIs for each GET method
	var newUris []nexus.RestURIs
	ConstructNewURIs(n, urisMap, &newUris)

	log.Debug().Msgf("New uris %v\n", newUris)

	n.NexusRestAPIGen.Uris = append(n.NexusRestAPIGen.Uris, newUris...)

	if eventType != model.Delete && specUnchanged {
		if model.CRDUnchanged(crdType, model.NewNodeInfo(n.Name, n.Hierarchy, children, links, n.IsSingleton,
			n.Description, n.DeferredDelete), n.NexusRestAPIGen) {
			log.Debug().Msgf("CRD %s is unchanged, not restarting the echo server", crdType)
			return nil
		}
		log.Debug().Msgf("CRD %s: node info or REST URIs are new or changed", crdType)
	}

	// It has stored the URI with the CRD type and CRD type with the Node Info.
	model.ConstructMapURIToURIInfo(eventType, urisMap)
	model.ConstructMapURIToCRDType(eventType, crdType, n.NexusRestAPIGen.Uris)
	model.ConstructMapCRDTypeToNode(eventType, crdType, n.Name, n.Hierarchy,
		children, links, n.IsSingleton, n.Description, n.DeferredDelete,
	)
	model.ConstructMapCRDTypeToRestUris(eventType, crdType, n.NexusRestAPIGen)

	// Restart echo server. The restart replays every known CRD's routes from the model
	// (EchoServer.ReplayNexusCRDRoutes), and the two Construct calls above already queued this
	// CRD's own URIs and type, so nothing else needs to be re-queued. Re-queuing every known CRD
	// here made startup quadratic: each of N CRD reconciles queued N notifications, each of which
	// re-registered routes, updated status and rebuilt the whole openapi spec.
	r.StopCh <- struct{}{}
	return nil
}

func (r *CustomResourceDefinitionReconciler) ProcessCrdSpec(crdType string,
	spec apiextensionsv1.CustomResourceDefinitionSpec, eventType model.EventType,
) error {
	// It has stored the CRD type with the CRD spec
	model.ConstructMapCRDTypeToSpec(eventType, crdType, spec)
	return nil
}

// ConstructNewURIs constructs the new URIs from ['status', 'children', 'links'] and store it in cache.
func ConstructNewURIs(n model.NexusAnnotation, urisMap map[string]model.RestURIInfo, newUris *[]nexus.RestURIs) {
	for _, uri := range n.NexusRestAPIGen.Uris {
		urisMap[uri.Uri] = model.RestURIInfo{
			TypeOfURI: model.DefaultURI,
		}
		for method := range uri.Methods {
			if method == http.MethodGet {
				statusURIPath := uri.Uri + "/status"
				addStatusURI(statusURIPath, model.StatusURI, uri, urisMap, newUris)

				for _, c := range []map[string]model.NodeHelperChild{n.Children, n.Links} {
					processChildOrLink(c, uri, urisMap, newUris)
				}
			}
		}
	}
}

func processChildOrLink(nodes map[string]model.NodeHelperChild, uri nexus.RestURIs,
	urisMap map[string]model.RestURIInfo, newUris *[]nexus.RestURIs,
) {
	// Map iteration order is random; the URIs must come out in the same order every time, or an
	// unchanged CRD looks changed (CRDUnchanged) and restarts the echo server.
	names := make([]string, 0, len(nodes))
	for name := range nodes {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		n := nodes[name]
		uriPath := uri.Uri + "/" + n.FieldName
		var t model.URIType
		if n.IsNamed {
			t = model.NamedLinkURI
		} else {
			t = model.SingleLinkURI
		}
		addURI(uriPath, t, uri, urisMap, newUris)
	}
}

// addURI adds the uriPath </root/{orgchart.Root}/leader/{management.Leader}/HR> to the urisMap and to the uris list.
//
// `parent` is the URI from which `uriPath` was derived. Its PathParams
// (alias → canonical groupKind map) and Headers must be inherited so
// the spec emitter can recognise that the synthesised URI's path
// tokens already cover the parent hierarchy and avoid emitting
// duplicate query/header parameters for the same node identity.
func addURI(uriPath string, typeOfURI model.URIType, parent nexus.RestURIs,
	urisMap map[string]model.RestURIInfo, uris *[]nexus.RestURIs,
) {
	newURI := nexus.RestURIs{
		Uri:        uriPath,
		PathParams: parent.PathParams,
		Headers:    parent.Headers,
		Methods: map[nexus.HTTPMethod]nexus.HTTPCodesResponse{
			http.MethodGet: nexus.DefaultHTTPGETResponses,
		},
	}
	urisMap[uriPath] = model.RestURIInfo{
		TypeOfURI: typeOfURI,
	}
	*uris = append(*uris, newURI)
}

func addStatusURI(uriPath string, typeOfURI model.URIType, parent nexus.RestURIs,
	urisMap map[string]model.RestURIInfo, uris *[]nexus.RestURIs,
) {
	newURI := nexus.RestURIs{
		Uri:        uriPath,
		PathParams: parent.PathParams,
		Headers:    parent.Headers,
		Methods: map[nexus.HTTPMethod]nexus.HTTPCodesResponse{
			http.MethodGet: nexus.DefaultHTTPGETResponses,
			http.MethodPut: nexus.DefaultHTTPPUTResponses,
		},
	}
	urisMap[uriPath] = model.RestURIInfo{
		TypeOfURI: typeOfURI,
	}
	*uris = append(*uris, newURI)
}
