package gh

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
)

// environ is os.Environ, a variable so tests can replace it.
var environ = os.Environ

func decodeJSON(resp *http.Response, out any) error {
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return fmt.Errorf("reading the response: %w", err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decoding the response: %w", err)
	}
	return nil
}
