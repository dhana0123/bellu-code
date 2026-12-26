package api

import "context"

// rSetupStatus is setup.status in api/openapi.json.
var rSetupStatus = route{"GET", "/api/setup/status"}

// SetupStatus is the first-run setup status of the Core (Requirement 21.147).
// Done is the number of finished steps among provider, intel and project.
type SetupStatus struct {
	Steps struct {
		Provider bool `json:"provider"`
		Intel    bool `json:"intel"`
		Project  bool `json:"project"`
	} `json:"steps"`
	Done      int  `json:"done"`
	Finished  bool `json:"finished"`
	Dismissed bool `json:"dismissed"`
}

// SetupStatus reads GET /api/setup/status.
func (c *Client) SetupStatus(ctx context.Context) (SetupStatus, error) {
	var v SetupStatus
	err := c.call(ctx, rSetupStatus, nil, nil, nil, &v)
	return v, err
}
