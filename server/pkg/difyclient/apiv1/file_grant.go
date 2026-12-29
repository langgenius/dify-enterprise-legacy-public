package apiv1

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
)

type FileGrants interface {
	Mint(ctx context.Context, req gen.FileGrantMintPayload) (*gen.FileGrantMintResponse, error)
	Resolve(ctx context.Context, grant string, req ResolveFilesRequest) (*ResolvedFiles, error)
	Content(ctx context.Context, fileID, token string) (*http.Response, error)
}

type ResolveFilesRequest struct {
	Files []gen.FileGrantFileRef `json:"files"`
}

type ResolvedFiles struct {
	Files []gen.ResolvedFileResponse `json:"files"`
}

type FileGrantsV1Client struct {
	Client *utils.Client
}

// Mint answers each OptionalFileIds entry on its own, so Ok on the returned
// OptionalFiles tells the two shapes apart -- a described file, or a reason it
// could not be described.
func (c *FileGrantsV1Client) Mint(ctx context.Context, req gen.FileGrantMintPayload) (*gen.FileGrantMintResponse, error) {
	res, err := c.Client.Inner.EnterpriseMintFileGrantWithResponse(ctx, req)
	if err := checkInner(res, err); err != nil {
		return nil, err
	}
	return expectJSON(res, res.JSON200)
}

// Resolve is hand-written, like Content.
// TODO: Resolve and Content live under /files/appdeploy, which the inner API
// spec does not cover yet; move them to a generated client once it does.
func (c *FileGrantsV1Client) Resolve(
	ctx context.Context,
	grant string,
	req ResolveFilesRequest,
) (*ResolvedFiles, error) {
	response, err := c.Client.PostWithHeaders(ctx, "/files/appdeploy/resolve", req, map[string]string{
		"Authorization": "Bearer " + grant,
	})
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	var resolved ResolvedFiles
	if err := json.NewDecoder(response.Body).Decode(&resolved); err != nil {
		return nil, fmt.Errorf("decode resolved files: %w", err)
	}
	return &resolved, nil
}

func (c *FileGrantsV1Client) Content(
	ctx context.Context,
	fileID string,
	token string,
) (*http.Response, error) {
	return c.Client.Get(ctx, "/files/appdeploy/"+fileID+"/content", map[string]string{"token": token})
}
