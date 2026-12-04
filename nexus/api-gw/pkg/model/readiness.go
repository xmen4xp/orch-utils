// Copyright (C) 2025 Intel Corporation
// SPDX-FileCopyrightText: 2025 Intel Corporation
//
// SPDX-License-Identifier: Apache-2.0

package model

import (
	"fmt"
	"strings"
)

// RoutesRegistered returns an error naming the first REST route that the model knows of, from a
// Nexus CRD or an ExtensionRestAPI, but that is not yet in GlobalRouteRegistry. Routes reach the
// registry asynchronously, after the reconcilers have recorded the CRD and extension specs, and
// the registry is rebuilt every time the echo server restarts, so an empty or partial registry
// means api-gw would still answer 404 for APIs it is about to serve.
func RoutesRegistered() error {
	for crdType, uris := range GetAllCrdTypeToRestUris() {
		for _, u := range uris {
			for method := range u.Methods {
				if _, ok := GlobalRouteRegistry.GetOwner(u.Uri, string(method)); !ok {
					return fmt.Errorf("route %s %s of %s is not registered yet", strings.ToUpper(string(method)), u.Uri, crdType)
				}
			}
		}
	}
	for name, spec := range GetAllExtensionRestAPISpecs() {
		methods := spec.Methods
		if len(methods) == 0 {
			methods = defaultExtensionMethods
		}
		for _, method := range methods {
			if _, ok := GlobalRouteRegistry.GetOwner(spec.URI, method); !ok {
				return fmt.Errorf("route %s %s of extension %s is not registered yet", strings.ToUpper(method), spec.URI, name)
			}
		}
	}
	return nil
}
