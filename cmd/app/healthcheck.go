package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

const healthcheckTimeout = 3 * time.Second

// healthcheckCmd lets a container image without a shell or HTTP client probe
// the server. It reads the same configuration as serve, except serve's flags.
var healthcheckCmd = &cobra.Command{
	Use:          "healthcheck",
	Short:        "Check that the server configured here is running",
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		v := viper.GetViper()
		return checkLiveness(cmd.Context(), v.GetString("server.host"), v.GetInt("server.port"))
	},
}

func checkLiveness(ctx context.Context, host string, port int) error {
	// A wildcard address is only meaningful for listening.
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "localhost"
	}
	ctx, cancel := context.WithTimeout(ctx, healthcheckTimeout)
	defer cancel()
	target := "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/livez" // NOSONAR: the probe stays on this machine; TLS terminates at the reverse proxy.
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	// The probe is always local, so never send it through a configured proxy.
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("health check failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("health check failed: %s returned %s", target, response.Status)
	}
	return nil
}
