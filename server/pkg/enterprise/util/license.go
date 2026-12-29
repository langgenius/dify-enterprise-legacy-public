package util

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

type LicenseServerResp struct {
	Code    int    `json:"code"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

// GetSignedLicenseFromServer return originalStr, err
func GetSignedLicenseFromServer(addr string, licenseID string, clusterID string) ([]byte, error) {
	var lsResp LicenseServerResp
	reqURL, err := url.JoinPath(addr, "/openapi/verify")
	if err != nil {
		return nil, err
	}
	values := map[string]string{"cluster_id": clusterID, "license_id": licenseID}
	reqBody, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, reqURL, bytes.NewBuffer(reqBody))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == http.StatusOK {
		return body, nil
	}

	if resp.StatusCode == http.StatusInternalServerError {
		err = json.Unmarshal(body, &lsResp)
		if err != nil {
			return nil, err
		}
		return nil, errors.New(lsResp.Message)
	}
	return nil, fmt.Errorf("connect to license server error code: %d", resp.StatusCode)
}
