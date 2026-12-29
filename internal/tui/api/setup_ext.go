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

// Routes of the vulnerability source and the Bellu Intel connection.
var (
	rVulnSource  = route{"GET", "/api/vuln/source"}
	rIntelStatus = route{"GET", "/api/intel/status"}
)

// VulnSource is the vulnerability data source in use: kind "basic" (OSV),
// "hosted" (Bellu Intel) or "own" (an own graph), and its label.
type VulnSource struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

// VulnSource reads GET /api/vuln/source.
func (c *Client) VulnSource(ctx context.Context) (VulnSource, error) {
	var v VulnSource
	err := c.call(ctx, rVulnSource, nil, nil, nil, &v)
	return v, err
}

// IntelStatus is the Bellu Intel connection of the Core.
type IntelStatus struct {
	State     string `json:"state"`
	Connected bool   `json:"connected"`
	Email     string `json:"email,omitempty"`
	Name      string `json:"name,omitempty"`
	IntelURL  string `json:"intelUrl,omitempty"`
}

// IntelStatus reads GET /api/intel/status.
func (c *Client) IntelStatus(ctx context.Context) (IntelStatus, error) {
	var v IntelStatus
	err := c.call(ctx, rIntelStatus, nil, nil, nil, &v)
	return v, err
}
