// Command adminapi-openapi reflects the public credential job HTTP contract in the generated spec.
package main

import (
	"fmt"
	"log"
	"os"

	openapi "github.com/google/gnostic-models/openapiv3"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: adminapi-openapi <openapi.yaml>")
	}
	if err := updateCredentialJobContract(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func updateCredentialJobContract(filename string) error {
	raw, err := os.ReadFile(filename)
	if err != nil {
		return err
	}
	doc, err := openapi.ParseDocument(raw)
	if err != nil {
		return err
	}

	for _, path := range []string{"/admin-api/v1/model-credential-jobs", "/admin-api/v1/tool-credential-jobs"} {
		if err := documentJobSubmission(findPath(doc, path).GetPost()); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	if err := requireWorkspaceID(findPath(doc, "/admin-api/v1/model-credentials").GetGet()); err != nil {
		return err
	}

	updated, err := doc.YAMLValue("Generated with protoc-gen-openapi\nhttps://github.com/google/gnostic/tree/master/cmd/protoc-gen-openapi")
	if err != nil {
		return err
	}
	return os.WriteFile(filename, updated, 0o644)
}

func findPath(doc *openapi.Document, path string) *openapi.PathItem {
	for _, item := range doc.GetPaths().GetPath() {
		if item.GetName() == path {
			return item.GetValue()
		}
	}
	return nil
}

func documentJobSubmission(operation *openapi.Operation) error {
	// The protoc plugin generates 200 from the RPC return type. The Enterprise HTTP encoder uses 202.
	for _, response := range operation.GetResponses().GetResponseOrReference() {
		if response.GetName() == "200" && response.GetValue().GetResponse() != nil {
			response.Name = "202"
			response.GetValue().GetResponse().Description = "Credential job accepted"
			operation.Parameters = append(operation.Parameters, &openapi.ParameterOrReference{
				Oneof: &openapi.ParameterOrReference_Parameter{
					Parameter: &openapi.Parameter{
						Name:        "Idempotency-Key",
						In:          "header",
						Description: "Reuse this key to replay the same submission.",
						Required:    true,
						Schema: &openapi.SchemaOrReference{
							Oneof: &openapi.SchemaOrReference_Schema{Schema: &openapi.Schema{Type: "string"}},
						},
					},
				},
			})
			return nil
		}
	}
	return fmt.Errorf("missing generated response for credential job submission")
}

func requireWorkspaceID(operation *openapi.Operation) error {
	for _, entry := range operation.GetParameters() {
		parameter := entry.GetParameter()
		if parameter.GetName() == "workspace_id" && parameter.GetIn() == "query" {
			parameter.Required = true
			return nil
		}
	}
	return fmt.Errorf("missing workspace_id parameter for model credential listing")
}
