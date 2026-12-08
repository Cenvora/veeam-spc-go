package v3_5_1

import veeamspc "github.com/Cenvora/veeam-spc-go"

// APIVersion is the VSPC REST API version this package was generated for.
const APIVersion = "3.5.1"

func init() {
	veeamspc.RegisterVersion(APIVersion, func(server string, d veeamspc.Doer, e veeamspc.EditorFunc) (any, error) {
		c, err := NewClientWithResponses(server, WithHTTPClient(d), WithRequestEditorFn(RequestEditorFn(e)))
		if err != nil {
			return nil, err
		}
		return c, nil
	})
}

// New returns the API 3.5.1 client for c. It shares c's connections and
// credentials and declares X-Client-Version 3.5.1 on every request.
func New(c *veeamspc.Client) (*ClientWithResponses, error) {
	return veeamspc.TypedFor[*ClientWithResponses](c, APIVersion)
}
