// Copyright (C) 2025 Intel Corporation
// SPDX-FileCopyrightText: 2025 Intel Corporation
//
// SPDX-License-Identifier: Apache-2.0

package model

import (
	"fmt"
	"net/http"
	"reflect"
	"sync"

	"github.com/open-edge-platform/infra-core/inventory/v2/pkg/logging"

	"github.com/vmware-tanzu/graph-framework-for-microservices/nexus/nexus"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const constDefaultChanSize = 100

// NexusCRDRestURIs bundles CRD type with its REST URIs for route registration.
type NexusCRDRestURIs struct {
	CRDType  string           // e.g., "datacenterses.datacenters.hd.cisco.com"
	RestURIs []nexus.RestURIs // REST URI specs from the CRD annotation
}

var (
	appName = "nexus-api-gw-model"
	log     = logging.GetLogger(appName)

	RestURIChan = make(chan NexusCRDRestURIs, constDefaultChanSize)
	CrdTypeChan = make(chan string, constDefaultChanSize)

	CrdTypeToRestUris      = make(map[string][]nexus.RestURIs)
	crdTypeToRestUrisMutex = &sync.Mutex{}

	// CRD name to CRD type (Gns.gns => gns.vmware.org).
	URIToCRDType      = make(map[string]string)
	uriToCRDTypeMutex = &sync.Mutex{}

	// URI to info about this URI.
	URIToURIInfo      = make(map[string]RestURIInfo)
	URIToURIInfoMutex = &sync.Mutex{}

	// CRD Type to NodeInfo (gns.vmware.org => NodeInfo{}).
	CrdTypeToNodeInfo      = make(map[string]NodeInfo)
	crdTypeToNodeInfoMutex = &sync.RWMutex{}

	// CRD Type to k8s spec (gns.vmware.org => CustomResourceDefinitionSpec).
	CrdTypeToSpec      = make(map[string]apiextensionsv1.CustomResourceDefinitionSpec)
	crdTypeToSpecMutex = &sync.Mutex{}

	DatamodelsChan                = make(chan string, constDefaultChanSize)
	DatamodelToDatamodelInfo      = make(map[string]DatamodelInfo)
	DatamodelToDatamodelInfoMutex = &sync.Mutex{}
)

func ConstructDatamodel(eventType EventType, name string, unstructuredObj *unstructured.Unstructured) {
	DatamodelToDatamodelInfoMutex.Lock()
	if eventType == Delete {
		delete(DatamodelToDatamodelInfo, name)
		DatamodelToDatamodelInfoMutex.Unlock()
		return
	}
	obj := unstructuredObj.Object

	spec, ok := obj["spec"].(map[string]interface{})
	if !ok {
		DatamodelToDatamodelInfoMutex.Unlock()
		fmt.Println("obj[spec] is not of type (map[string]interface{})")
		return
	}

	log.Debug().Msgf("ConstructDatamodel: Spec: %#v", spec)
	title, ok := spec["title"]
	if !ok {
		DatamodelToDatamodelInfoMutex.Unlock()
		return
	}
	titleInString, ok := title.(string)
	if !ok {
		DatamodelToDatamodelInfoMutex.Unlock()
		fmt.Println("title is not of type string")
		return
	}
	datamodelName := name
	DatamodelToDatamodelInfo[datamodelName] = DatamodelInfo{
		Title: titleInString,
	}
	log.Debug().Msgf("ConstructDatamodel: Datamodel info: %v", DatamodelToDatamodelInfo)
	DatamodelToDatamodelInfoMutex.Unlock()

	// Push to chan - MUST be outside mutex to avoid deadlock
	DatamodelsChan <- datamodelName
}

func ConstructMapURIToCRDType(eventType EventType, crdType string, apiURIs []nexus.RestURIs) {
	uriToCRDTypeMutex.Lock()
	defer uriToCRDTypeMutex.Unlock()

	if eventType == Delete {
		for uri, cType := range URIToCRDType {
			if cType == crdType {
				delete(URIToCRDType, uri)
			}
		}
	}

	for _, u := range apiURIs {
		URIToCRDType[u.Uri] = crdType
	}
}

func NewNodeInfo(name string, parentHierarchy []string, children, links map[string]NodeHelperChild,
	isSingleton bool, description string, deferredDelete bool,
) NodeInfo {
	return NodeInfo{
		Name:            name,
		ParentHierarchy: parentHierarchy,
		Children:        children,
		Links:           links,
		IsSingleton:     isSingleton,
		Description:     description,
		DeferredDelete:  deferredDelete,
	}
}

// CrdSpecUnchanged reports whether the cache already holds exactly this CRD spec.
func CrdSpecUnchanged(crdType string, spec apiextensionsv1.CustomResourceDefinitionSpec) bool {
	cached, ok := GetCrdTypeToSpec(crdType)
	return ok && reflect.DeepEqual(cached, spec)
}

// CRDUnchanged reports whether the cache already holds exactly this node info and these REST URIs for
// crdType, i.e. reconstructing them would change nothing and no route needs to be re-registered.
func CRDUnchanged(crdType string, info NodeInfo, restSpec nexus.RestAPISpec) bool {
	cachedInfo, ok := GetCRDTypeToNodeInfo(crdType)
	if !ok || !reflect.DeepEqual(cachedInfo, info) {
		return false
	}
	cachedURIs, ok := GetRestUris(crdType)
	return ok && reflect.DeepEqual(cachedURIs, WithPatchAlias(restSpec.Uris))
}

func ConstructMapCRDTypeToNode(eventType EventType, crdType, name string, parentHierarchy []string,
	children, links map[string]NodeHelperChild, isSingleton bool, description string, deferredDelete bool,
) {
	crdTypeToNodeInfoMutex.Lock()
	if eventType == Delete {
		delete(CrdTypeToNodeInfo, crdType)
	}

	CrdTypeToNodeInfo[crdType] = NewNodeInfo(name, parentHierarchy, children, links, isSingleton, description, deferredDelete)
	crdTypeToNodeInfoMutex.Unlock()

	// Push new CRD Type to chan - MUST be outside mutex to avoid deadlock
	CrdTypeChan <- crdType
}

func GetCRDTypeToNodeInfo(crdType string) (NodeInfo, bool) {
	crdTypeToNodeInfoMutex.RLock()
	defer crdTypeToNodeInfoMutex.RUnlock()

	info, ok := CrdTypeToNodeInfo[crdType]
	return info, ok
}

func GetDatamodel(name string) (DatamodelInfo, bool) {
	DatamodelToDatamodelInfoMutex.Lock()
	defer DatamodelToDatamodelInfoMutex.Unlock()

	info, ok := DatamodelToDatamodelInfo[name]
	return info, ok
}

func ConstructMapCRDTypeToSpec(eventType EventType, crdType string, spec apiextensionsv1.CustomResourceDefinitionSpec) {
	crdTypeToSpecMutex.Lock()
	defer crdTypeToSpecMutex.Unlock()

	if eventType == Delete {
		delete(CrdTypeToSpec, crdType)
	}
	log.Debug().Msgf("Constructing map CRD type to spec for %s %#v", crdType, spec)
	CrdTypeToSpec[crdType] = spec
}

func GetRestUris(crdType string) ([]nexus.RestURIs, bool) {
	crdTypeToRestUrisMutex.Lock()
	defer crdTypeToRestUrisMutex.Unlock()

	uris, ok := CrdTypeToRestUris[crdType]
	return uris, ok
}

func ConstructMapCRDTypeToRestUris(eventType EventType, crdType string, restSpec nexus.RestAPISpec) {
	crdTypeToRestUrisMutex.Lock()
	if eventType == Delete {
		delete(CrdTypeToRestUris, crdType)
		crdTypeToRestUrisMutex.Unlock()
		return
	}

	uris := WithPatchAlias(restSpec.Uris)
	log.Debug().Msgf("Constructing map CRD type to rest uris for %s %v", crdType, uris)
	CrdTypeToRestUris[crdType] = uris
	crdTypeToRestUrisMutex.Unlock()

	// Push new uris to chan - MUST be outside mutex to avoid deadlock
	RestURIChan <- NexusCRDRestURIs{
		CRDType:  crdType,
		RestURIs: uris,
	}
}

// WithPatchAlias returns uris with a PATCH method (sharing the PUT responses) added to every URI that
// has PUT. It never modifies uris or the Methods maps they hold: those maps are shared with the cache
// and read concurrently, so a URI that needs the alias gets a copy of its Methods map.
func WithPatchAlias(uris []nexus.RestURIs) []nexus.RestURIs {
	if uris == nil {
		return nil
	}
	out := make([]nexus.RestURIs, len(uris))
	for i, u := range uris {
		if putResponses, ok := u.Methods[http.MethodPut]; ok {
			if _, hasPatch := u.Methods[http.MethodPatch]; !hasPatch {
				methods := make(map[nexus.HTTPMethod]nexus.HTTPCodesResponse, len(u.Methods)+1)
				for m, r := range u.Methods {
					methods[m] = r
				}
				methods[http.MethodPatch] = putResponses
				u.Methods = methods
			}
		}
		out[i] = u
	}
	return out
}

func ConstructMapURIToURIInfo(eventType EventType, m map[string]RestURIInfo) {
	URIToURIInfoMutex.Lock()
	defer URIToURIInfoMutex.Unlock()

	if eventType == Delete {
		for k := range m {
			delete(URIToURIInfo, k)
		}
	}
	for k, v := range m {
		URIToURIInfo[k] = v
	}
}

func GetURIInfo(uriPath string) (RestURIInfo, bool) {
	URIToURIInfoMutex.Lock()
	defer URIToURIInfoMutex.Unlock()
	info, ok := URIToURIInfo[uriPath]
	return info, ok
}

func SetURIToCRDType(uri, crdType string) {
	uriToCRDTypeMutex.Lock()
	defer uriToCRDTypeMutex.Unlock()
	URIToCRDType[uri] = crdType
}

func GetURIToCRDType(uri string) (string, bool) {
	uriToCRDTypeMutex.Lock()
	defer uriToCRDTypeMutex.Unlock()
	crdType, ok := URIToCRDType[uri]
	return crdType, ok
}

func GetCrdTypeToSpec(crdType string) (apiextensionsv1.CustomResourceDefinitionSpec, bool) {
	crdTypeToSpecMutex.Lock()
	defer crdTypeToSpecMutex.Unlock()
	spec, ok := CrdTypeToSpec[crdType]
	return spec, ok
}

func GetAllCrdTypeToNodeInfo() map[string]NodeInfo {
	crdTypeToNodeInfoMutex.RLock()
	defer crdTypeToNodeInfoMutex.RUnlock()
	result := make(map[string]NodeInfo, len(CrdTypeToNodeInfo))
	for k, v := range CrdTypeToNodeInfo {
		result[k] = v
	}
	return result
}

func GetAllURIToURIInfo() map[string]RestURIInfo {
	URIToURIInfoMutex.Lock()
	defer URIToURIInfoMutex.Unlock()
	result := make(map[string]RestURIInfo, len(URIToURIInfo))
	for k, v := range URIToURIInfo {
		result[k] = v
	}
	return result
}

func GetAllDatamodelInfo() map[string]DatamodelInfo {
	DatamodelToDatamodelInfoMutex.Lock()
	defer DatamodelToDatamodelInfoMutex.Unlock()
	result := make(map[string]DatamodelInfo, len(DatamodelToDatamodelInfo))
	for k, v := range DatamodelToDatamodelInfo {
		result[k] = v
	}
	return result
}

// GetAllCrdTypeToRestUris returns a snapshot of the map. The slices, and the Methods maps inside them,
// are shared with the cache and must be treated as read-only (the cache never mutates them either).
func GetAllCrdTypeToRestUris() map[string][]nexus.RestURIs {
	crdTypeToRestUrisMutex.Lock()
	defer crdTypeToRestUrisMutex.Unlock()
	result := make(map[string][]nexus.RestURIs, len(CrdTypeToRestUris))
	for k, v := range CrdTypeToRestUris {
		result[k] = v
	}
	return result
}

// GetPathAliasForCanonical looks up the URI path-param alias for a canonical
// groupKind on a specific URI template. Returns "" if the URI is not found,
// or if no alias is configured (caller should fall back to the canonical
// name).
//
// Example: for URI "/v1/organizations/{org}/projects/{project}" with
// PathParams {"org": "orgs.Org", "project": "projects.Project"}, calling
// GetPathAliasForCanonical(uri, "orgs.Org") returns "org".
func GetPathAliasForCanonical(uri, canonical string) string {
	crdType, ok := GetURIToCRDType(uri)
	if !ok {
		return ""
	}
	uris, ok := GetRestUris(crdType)
	if !ok {
		return ""
	}
	for _, r := range uris {
		if r.Uri != uri {
			continue
		}
		for alias, c := range r.PathParams {
			if c == canonical {
				return alias
			}
		}
	}
	return ""
}
