// SPDX-FileCopyrightText: (C) 2025 Intel Corporation
// SPDX-License-Identifier: Apache-2.0

package generator_test

import (
	"encoding/json"
	"go/format"
	"os"
	"strings"

	"github.com/vmware-tanzu/graph-framework-for-microservices/compiler/pkg/util"
	"gopkg.in/yaml.v2"

	"github.com/vmware-tanzu/graph-framework-for-microservices/compiler/pkg/parser/rest"
	"github.com/vmware-tanzu/graph-framework-for-microservices/nexus/nexus"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	"github.com/vmware-tanzu/graph-framework-for-microservices/compiler/pkg/generator"
	"github.com/vmware-tanzu/graph-framework-for-microservices/compiler/pkg/parser"
)

const (
	baseGroupName               = "tsm.tanzu.vmware.com"
	crdModulePath               = "nexustempmodule/"
	examplePath                 = "../../example/"
	exampleDSLPath              = examplePath + "datamodel"
	exampleCRDOutputPath        = examplePath + "output/_rendered_templates/"
	exampleCRDApisOutputPath    = exampleCRDOutputPath + "apis"
	gnsExamplePath              = exampleCRDApisOutputPath + "/gns.tsm.tanzu.vmware.com/"
	gnsDocPath                  = gnsExamplePath + "v1/doc.go"
	gnsRegisterGroupPath        = gnsExamplePath + "register.go"
	gnsRegisterCRDPath          = gnsExamplePath + "v1/register.go"
	gnsTypesPath                = gnsExamplePath + "v1/types.go"
	gnsCrdBasePath              = exampleCRDOutputPath + "crds/gns_gns.yaml"
	exampleCRDClientOutputPath  = exampleCRDOutputPath + "/nexus-client/client.go"
	exampleCRDHelperOutputPath  = exampleCRDOutputPath + "/helper/helper.go"
	gglToolOutputPath           = exampleCRDOutputPath + "/nexus-gql/tools.go"
	gglResolverOutputPath       = exampleCRDOutputPath + "/nexus-gql/graph/resolver.go"
	gglSchemaResolverOutputPath = exampleCRDOutputPath + "/nexus-gql/graph/schema.resolvers.go"
)

var _ = Describe("Template renderers tests", func() {
	var (
		pkgs       parser.Packages
		pkg        parser.Package
		parentsMap map[string]parser.NodeHelper
		ok         bool
		methods    map[string]nexus.HTTPMethodsResponses
		codes      map[string]nexus.HTTPCodesResponse
		gql        generator.GraphDetails
	)

	BeforeEach(func() {
		pkgs = parser.ParseDSLPkg(exampleDSLPath)
		pkg, ok = pkgs["github.com/vmware-tanzu/graph-framework-for-microservices/compiler/example/datamodel/config/gns"]
		Expect(ok).To(BeTrue())
		graphqlQueries := parser.ParseGraphqlQuerySpecs(pkgs)
		graph, _, _ := parser.ParseDSLNodes(exampleDSLPath, baseGroupName, pkgs, graphqlQueries)
		parentsMap = parser.CreateParentsMap(graph)
		Expect(parentsMap).To(HaveLen(15))

		methods, codes = rest.ParseResponses(pkgs)
		gql.BaseImportPath = crdModulePath
		var err error
		gql.Nodes, err = generator.GenerateGraphqlResolverVars(baseGroupName, crdModulePath, pkgs, parentsMap)
		Expect(err).NotTo(HaveOccurred())
	})

	It("should parse doc template", func() {
		docBytes, err := generator.RenderDocTemplate(baseGroupName, pkg)
		Expect(err).NotTo(HaveOccurred())
		formatted, err := format.Source(docBytes.Bytes())
		Expect(err).NotTo(HaveOccurred())

		expectedDoc, err := os.ReadFile(gnsDocPath)
		Expect(err).NotTo(HaveOccurred())

		Expect(string(formatted)).To(Equal(string(expectedDoc)))
	})

	It("should parse register group template", func() {
		regBytes, err := generator.RenderRegisterGroupTemplate(baseGroupName, pkg)
		Expect(err).NotTo(HaveOccurred())
		formatted, err := format.Source(regBytes.Bytes())
		Expect(err).NotTo(HaveOccurred())

		expectedRegisterGroup, err := os.ReadFile(gnsRegisterGroupPath)
		Expect(err).NotTo(HaveOccurred())

		Expect(string(formatted)).To(Equal(string(expectedRegisterGroup)))
	})

	It("should parse register CRD template", func() {
		regBytes, err := generator.RenderRegisterCRDTemplate(crdModulePath, baseGroupName, pkg)
		Expect(err).NotTo(HaveOccurred())
		formatted, err := format.Source(regBytes.Bytes())
		Expect(err).NotTo(HaveOccurred())

		expectedRegisterCRD, err := os.ReadFile(gnsRegisterCRDPath)
		Expect(err).NotTo(HaveOccurred())

		Expect(string(formatted)).To(Equal(string(expectedRegisterCRD)))
	})

	It("should parse base crd template", func() {
		files, err := generator.RenderCRDBaseTemplate(baseGroupName, pkg, parentsMap, methods, codes)
		Expect(err).NotTo(HaveOccurred())
		Expect(files).To(HaveLen(5))

		expectedSdk, err := os.ReadFile(gnsCrdBasePath)
		Expect(err).NotTo(HaveOccurred())

		Expect("gns_gns.yaml").To(Or(Equal(files[1].Name), Equal(files[2].Name)))
		Expect(string(expectedSdk)).To(Or(Equal(files[1].File.String()), Equal(files[2].File.String())))
	})

	When("nexus-deferred-delete annotation is added in the DSL", func() {
		It("should set deferred-delete to true in the nexus annotation of the CRD", func() {
			data, err := os.ReadFile(gnsCrdBasePath)
			Expect(err).NotTo(HaveOccurred())

			var crd map[string]interface{}
			Expect(yaml.Unmarshal(data, &crd)).To(Succeed())

			nexus := crd["metadata"].(map[interface{}]interface{})["annotations"].(map[interface{}]interface{})["nexus"].(string)

			var nexusData map[string]interface{}
			Expect(json.Unmarshal([]byte(nexus), &nexusData)).To(Succeed())
			Expect(nexusData["deferred-delete"]).To(BeTrue())
		})
	})

	It("should parse types template", func() {
		typesBytes, err := generator.RenderTypesTemplate(crdModulePath, pkg)
		Expect(err).NotTo(HaveOccurred())

		formatted, err := format.Source(typesBytes.Bytes())
		Expect(err).NotTo(HaveOccurred())

		expectedTypes, err := os.ReadFile(gnsTypesPath)
		Expect(err).NotTo(HaveOccurred())

		Expect(string(formatted)).To(Equal(string(expectedTypes)))
	})

	It("should parse client template", func() {
		clientsBytes, err := generator.RenderClientTemplate(baseGroupName, crdModulePath, pkgs, parentsMap)
		Expect(err).NotTo(HaveOccurred())

		formatted, err := format.Source(clientsBytes.Bytes())
		Expect(err).NotTo(HaveOccurred())

		expectedTypes, err := os.ReadFile(exampleCRDClientOutputPath)
		Expect(err).NotTo(HaveOccurred())

		Expect(string(formatted)).To(Equal(string(expectedTypes)))
	})

	When("a node is annotated nexus-deferred-delete", func() {
		// funcBody returns the source of the generated method `<name>` (up to the next top-level func).
		funcBody := func(src, name string) string {
			idx := strings.Index(src, ") "+name+"(ctx context.Context")
			Expect(idx).To(BeNumerically(">=", 0), "expected to find method %s in the generated client", name)
			fstart := strings.LastIndex(src[:idx], "func ")
			rest := src[fstart:]
			if end := strings.Index(rest[len("func "):], "\nfunc "); end >= 0 {
				return rest[:end+len("func ")]
			}
			return rest
		}

		It("should always pre-scan for a live deferred-delete descendant, even on a deferred-delete node itself", func() {
			clientsBytes, err := generator.RenderClientTemplate(baseGroupName, crdModulePath, pkgs, parentsMap)
			Expect(err).NotTo(HaveOccurred())
			formatted, err := format.Source(clientsBytes.Bytes())
			Expect(err).NotTo(HaveOccurred())
			src := string(formatted)

			// Gns is annotated `nexus-deferred-delete: true` and has children. Its own delete
			// must still pre-scan its own subtree for a live deferred-delete descendant (the
			// universal check, regardless of Gns's own DeferredDelete status) before being
			// accepted; once accepted, cascade into SvcGroup/AccessControlPolicy is skipped as
			// before -- deferred-delete nodes never cascade into their own children.
			gnsDelete := funcBody(src, "DeleteGnsByName")
			Expect(gnsDelete).To(ContainSubstring("blockingDeferredDescendant("))
			Expect(gnsDelete).To(ContainSubstring("cannot be deleted as"))
			Expect(gnsDelete).NotTo(ContainSubstring("DeleteSvcGroupByName"))
			Expect(gnsDelete).NotTo(ContainSubstring("DeleteAccessControlPolicyByName"))
			Expect(gnsDelete).To(ContainSubstring("Gnses().Delete(ctx"))

			// A non-deferred parent (Config) must still cascade into its Gns children, gated by
			// the same pre-scan.
			cfgDelete := funcBody(src, "DeleteConfigByName")
			Expect(cfgDelete).To(ContainSubstring("blockingDeferredDescendant("))
			Expect(cfgDelete).To(ContainSubstring("cannot be deleted as"))
			Expect(cfgDelete).To(ContainSubstring("childNamesConfigConfigGNS("))
			Expect(cfgDelete).To(ContainSubstring("DeleteGnsByName"))

			// A deferred-delete node must also get FinalizeDelete<Node>ByName, which cascades
			// into children via the normal Delete<Child>ByName (not a force-everything call)
			// and only removes its own finalizer.
			Expect(src).To(ContainSubstring("func (group *GnsTsmV1) FinalizeDeleteGnsByName("))
			gnsFinalize := funcBody(src, "FinalizeDeleteGnsByName")
			Expect(gnsFinalize).To(ContainSubstring("nexusDeferredDeleteAnnotation"))
			// An object that is already gone has nothing to finalize: return nil before any
			// children are listed (they cannot be listed without its labels).
			Expect(strings.Index(gnsFinalize, "errors.IsNotFound(getErr)")).To(BeNumerically(">=", 0))
			Expect(strings.Index(gnsFinalize, "errors.IsNotFound(getErr)")).To(BeNumerically("<", strings.Index(gnsFinalize, "childNames")))
			Expect(gnsFinalize).NotTo(ContainSubstring("FinalizeDeleteSvcGroupByName"))
			// The trailing delete must be a raw, check-free call -- not a call back into
			// DeleteGnsByName's own pre-check, which would run too late (after the finalizer
			// patch may have already let the object be garbage-collected) and incorrectly
			// (FinalizeDelete has already made its deliberate decision to proceed).
			Expect(gnsFinalize).NotTo(ContainSubstring("DeleteGnsByName(ctx, hashedName)"))
			Expect(gnsFinalize).To(ContainSubstring("Gnses().Delete(ctx, hashedName, metav1.DeleteOptions{})"))

			// FinalizeDelete<Node>ByName must only be generated for deferred-delete nodes --
			// Config is not deferred-delete, so it must not get this method at all.
			Expect(src).NotTo(ContainSubstring("FinalizeDeleteConfigByName"))

			// The pre-scan must thread the dynamic client through, and read live data (List),
			// not the local children cache, so it sees every live instance regardless of
			// whether this process has subscribed to or created it.
			Expect(gnsDelete).To(ContainSubstring("blockingDeferredDescendant(ctx, group.client.DynamicClient"))
			Expect(src).To(ContainSubstring("func describeBlocker(obj unstructured.Unstructured) string {"))
			Expect(src).To(ContainSubstring("obj.GetKind() + \" \" + displayName"))
			Expect(src).To(ContainSubstring("dynamicClient.Resource(gvrForCrdName(childCRD)).List(ctx,"))
			Expect(src).To(ContainSubstring("var crdHasDeferredDescendant"))
			Expect(src).To(ContainSubstring("var crdHierarchy"))
		})
	})

	When("the client reads from its informer cache", func() {
		var src string

		// funcBody returns the source of the generated function whose signature starts with sig
		// (up to the next top-level func).
		funcBody := func(sig string) string {
			idx := strings.Index(src, sig)
			ExpectWithOffset(1, idx).To(BeNumerically(">=", 0), "expected to find %q in the generated client", sig)
			rest := src[idx:]
			if end := strings.Index(rest[len("func "):], "\nfunc "); end >= 0 {
				return rest[:end+len("func ")]
			}
			return rest
		}

		BeforeEach(func() {
			clientsBytes, err := generator.RenderClientTemplate(baseGroupName, crdModulePath, pkgs, parentsMap)
			Expect(err).NotTo(HaveOccurred())
			formatted, err := format.Source(clientsBytes.Bytes())
			Expect(err).NotTo(HaveOccurred())
			src = string(formatted)
		})

		It("should give the fake client's dynamic client a list kind for every node", func() {
			fake := funcBody("func NewFakeClient() *Clientset {")
			Expect(fake).To(ContainSubstring("NewSimpleDynamicClientWithCustomListKinds("))
			Expect(strings.Count(fake, "gvrForCrdName(")).To(Equal(len(parentsMap)))
			Expect(fake).To(MatchRegexp(`gvrForCrdName\("configs\.config\.tsm\.tanzu\.vmware\.com"\):\s+"ConfigList"`))
		})

		It("should expose HasSynced on the clientset and on every node's chainer", func() {
			Expect(src).To(ContainSubstring("func (c *Clientset) HasSynced() bool {"))
			Expect(src).To(ContainSubstring("func (c *Clientset) WaitForCacheSync(ctx context.Context, syncs ...func() bool) error {"))
			Expect(strings.Count(src, "Chainer) HasSynced() bool {")).To(Equal(len(parentsMap)))
			Expect(strings.Count(src, "Chainer) link(key string, informer cache.SharedIndexInformer) {")).To(Equal(len(parentsMap)))

			// A type that is not subscribed must never report synced, and nothing subscribed
			// must never report the client synced: the safe answer is "not yet".
			Expect(funcBody("func (c *Clientset) HasSynced() bool {")).To(ContainSubstring("return subscribed && synced"))
			Expect(funcBody("func (c *Clientset) WaitForCacheSync(")).To(ContainSubstring("ErrCacheNotSynced"))
			Expect(funcBody("func (c *configConfigTsmV1Chainer) HasSynced() bool {")).To(ContainSubstring("return ok && s.(subscription).hasSynced()"))
		})

		It("should drop only the failed informer's subscription when registering its handler fails", func() {
			child := funcBody("func (c *configConfigTsmV1Chainer) link(")
			Expect(child).To(ContainSubstring("subscriptionMap.CompareAndDelete(key, cur)"))
			Expect(child).To(ContainSubstring("informer == informer"))
			// The informer has already stopped, so its stop channel is already closed.
			Expect(child).NotTo(ContainSubstring("close("))
		})

		It("should track the registration of every informer it starts", func() {
			// Every path that creates an informer must go through link, so none is left
			// without a registration whose HasSynced HasSynced can report.
			Expect(strings.Count(src, "subscribe(key, informer)")).To(Equal(strings.Count(src, "c.link(key, informer)") + strings.Count(src, "chainer.link(key, informer)")))
			// A root node has no parent to link to, so it gets a no-op handler just for the
			// registration; a child gets the parent/child cache handlers.
			Expect(funcBody("func (c *rootRootTsmV1Chainer) link(")).To(ContainSubstring("informer.AddEventHandler("))
			child := funcBody("func (c *configConfigTsmV1Chainer) link(")
			Expect(child).To(ContainSubstring("c.RegisterAddCallback(c.addCallback)"))
			Expect(child).To(ContainSubstring("setSyncRegistration(key, reg)"))
		})

		It("should not serve a cold cache as if it were complete", func() {
			// Until a type's informer has synced, lists go to the server...
			listConfigs := funcBody("func (group *ConfigTsmV1) ListConfigs(")
			Expect(listConfigs).To(ContainSubstring("cacheable && s.(subscription).hasSynced()"))
			// ...and the cache applies the label selector, so a list answers the same cold and warm.
			Expect(listConfigs).To(ContainSubstring("k8slabels.Parse(opts.LabelSelector)"))
			Expect(listConfigs).To(ContainSubstring(`opts.FieldSelector == ""`))

			// ...a named child lookup does not trust a missing cache entry, and reports
			// ChildNotFound only when the server agrees...
			getFooExample := funcBody("func (obj *ConfigConfig) GetFooExample(")
			Expect(getFooExample).To(ContainSubstring("cold := cacheCold(\"footypeabcs.config.tsm.tanzu.vmware.com\")"))
			Expect(getFooExample).To(ContainSubstring("!cold && IsChildExists("))
			Expect(getFooExample).To(ContainSubstring("cold && errors.IsNotFound(err)"))

			// ...children are listed from the server, and a failure is an error, never an
			// empty result...
			getAll := funcBody("func (obj *ConfigConfig) GetAllFooExample(")
			Expect(getAll).To(ContainSubstring("cacheCold("))
			Expect(getAll).To(ContainSubstring("serverChildrenConfigConfigFooExample("))
			Expect(funcBody("func (obj *ConfigConfig) GetAllFooExampleIter(")).To(ContainSubstring("result.err = err"))
			Expect(funcBody("func (n *ConfigConfigFooExample) Next(")).To(ContainSubstring("return nil, n.err"))
			Expect(funcBody("func (c *Clientset) serverChildrenConfigConfigFooExample(")).To(ContainSubstring("ErrCacheNotSynced"))

			// ...and a cascade delete or finalize never decides a node has no children from a
			// cold cache.
			for _, sig := range []string{"func (group *ConfigTsmV1) DeleteConfigByName(", "func (group *GnsTsmV1) FinalizeDeleteGnsByName("} {
				body := funcBody(sig)
				if strings.Contains(sig, "DeleteConfigByName") {
					Expect(body).To(ContainSubstring("childNamesConfigConfigGNS("))
				}
				Expect(body).NotTo(ContainSubstring("GetChildren("))
			}
			Expect(funcBody("func (c *Clientset) childNamesConfigConfigGNS(")).To(ContainSubstring("if !cacheStale("))

			// Destructive paths also treat a type that was never subscribed as stale, and the
			// server fallback pages its lists.
			Expect(funcBody("func (obj *ConfigConfig) DeleteFooExample(")).To(ContainSubstring(`cacheStale("footypeabcs.config.tsm.tanzu.vmware.com", true)`))
			Expect(funcBody("func (c *Clientset) serverChildrenConfigConfigFooExample(")).To(ContainSubstring("childListPageSize"))
		})
	})

	It("should parse helper template", func() {
		helperBytes, err := generator.RenderHelperTemplate(parentsMap, crdModulePath)
		Expect(err).NotTo(HaveOccurred())

		formatted, err := format.Source(helperBytes.Bytes())
		Expect(err).NotTo(HaveOccurred())

		expectedTypes, err := os.ReadFile(exampleCRDHelperOutputPath)
		Expect(err).NotTo(HaveOccurred())

		Expect(string(formatted)).To(Equal(string(expectedTypes)))
	})

	// Path:"example/output/_rendered_templates/nexus-gql/server.go"
	It("should parse nexus-gql server template", func() {
		var vars generator.ServerVars
		vars.BaseImportPath = crdModulePath
		_, err := generator.RenderGqlServerTemplate(vars)
		Expect(err).NotTo(HaveOccurred())
	})

	// Path:"example/output/_rendered_templates/nexus-gql/graph/schema.graphqls"
	It("should parse graph schema graphql template", func() {
		_, err := generator.RenderGraphqlSchemaTemplate(gql, crdModulePath)
		Expect(err).NotTo(HaveOccurred())
	})

	// Path:"example/output/_rendered_templates/nexus-gql/gqlgen.yml"
	It("should parse nexus-gql gqlgen config template", func() {
		_, err := generator.RenderGQLGenTemplate(gql, crdModulePath)
		Expect(err).NotTo(HaveOccurred())
	})

	// Path:"example/output/_rendered_templates/nexus-gql/graph/graphqlResolver.go"
	It("should parse graphql resolver template", func() {
		_, err := generator.RenderGraphqlResolverTemplate(gql, crdModulePath)
		Expect(err).NotTo(HaveOccurred())
	})

	It("should test GetPackageName ", func() {
		expectedPackageName := "tsm_tanzu_vmware_com"

		groupName := "tsm-tanzu.vmware.com"
		packageName := util.GetPackageName(groupName)
		Expect(packageName).To(Equal(expectedPackageName))

		groupName = "tsm.tanzu-vmware.com"
		packageName = util.GetPackageName(groupName)
		Expect(packageName).To(Equal(expectedPackageName))
	})

	It("should test GetGroupGoName", func() {
		expectedGroupGoName := "Tsm"
		groupName := "tsm-tanzu.vmware.com"
		packageName := util.GetGroupGoName(groupName)
		Expect(packageName).To(Equal(expectedGroupGoName))
	})

	It("should handle hyphen in group-name", func() {
		datamodelPath := "../../example/test-utils/group-name-with-hyphen-datamodel"
		groupName := "tsm-tanzu.vmware.com"
		crdModulePath := "../../example/test-utils/output-group-name-with-hyphen-datamodel/crd_generated/"
		outputDir := "../../example/test-utils/output-group-name-with-hyphen-datamodel/crd_generated"

		pkgs := parser.ParseDSLPkg(datamodelPath)
		graphlqQueries := parser.ParseGraphqlQuerySpecs(pkgs)
		graph, nonNexusTypes, fileset := parser.ParseDSLNodes(datamodelPath, groupName, pkgs, graphlqQueries)
		methods, codes := rest.ParseResponses(pkgs)
		err := generator.RenderCRDTemplate(groupName, crdModulePath, pkgs, graph, outputDir, methods, codes, nonNexusTypes, fileset, nil)
		Expect(err).NotTo(HaveOccurred())
	})
})
