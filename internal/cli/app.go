// Package cli defines the hub5 command-line interface.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	hub5 "github.com/lexwebb/virgin-hub-5-management-api"
	apispec "github.com/lexwebb/virgin-hub-5-management-api/openapi"
	cli "github.com/urfave/cli/v3"
	"golang.org/x/term"
)

// Version is set at build time for tagged releases.
var Version = "dev"

// New builds the hub5 command tree.
func New() *cli.Command {
	return &cli.Command{
		Name:                  "hub5",
		Usage:                 "Read and manage a Virgin Media Hub 5 on your local network",
		Version:               Version,
		EnableShellCompletion: true,
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "url", Value: "https://192.168.0.1/rest/v1", Sources: cli.EnvVars("HUB5_URL"), Usage: "Hub API base URL"},
			&cli.StringFlag{Name: "ca-cert", Sources: cli.EnvVars("HUB5_CA_CERT"), Usage: "PEM certificate to trust for the Hub"},
			&cli.BoolFlag{Name: "insecure", Sources: cli.EnvVars("HUB5_INSECURE"), Usage: "Skip TLS certificate verification (unsafe; use only on a trusted LAN)"},
		},
		Commands: []*cli.Command{
			{Name: "info", Usage: "Show Hub model and firmware information", Action: func(ctx context.Context, cmd *cli.Command) error {
				return printEndpoint(ctx, cmd, "/system/info")
			}},
			{Name: "dhcp", Usage: "Show or configure IPv4 DHCP settings", Action: func(ctx context.Context, cmd *cli.Command) error {
				return printEndpoint(ctx, cmd, "/network/ipv4/dhcp")
			}, Commands: []*cli.Command{{
				Name:      "set",
				Usage:     "Preview or apply IPv4 DHCP settings",
				ArgsUsage: "",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "start-address", Usage: "First address in the DHCP pool"},
					&cli.StringFlag{Name: "end-address", Usage: "Last address in the DHCP pool"},
					&cli.StringFlag{Name: "subnet-mask", Usage: "IPv4 subnet mask"},
					&cli.IntFlag{Name: "lease-seconds", Usage: "DHCP lease time in seconds (120 to 604800)"},
					&cli.BoolFlag{Name: "enable", Usage: "Enable the DHCP server"},
					&cli.BoolFlag{Name: "disable", Usage: "Disable the DHCP server"},
					&cli.BoolFlag{Name: "apply", Usage: "Send the change (without this flag, only preview)"},
					&cli.BoolFlag{Name: "confirm-disruption", Usage: "Confirm pool/subnet changes that can interrupt connectivity and delete related rules"},
				},
				Action: runDHCPSet,
			}}},
			{Name: "devices", Usage: "List connected or known devices", Flags: []cli.Flag{
				&cli.BoolFlag{Name: "all", Usage: "Include devices that are not currently connected"},
			}, Action: func(ctx context.Context, cmd *cli.Command) error {
				path := "/network/hosts?connectedOnly=true"
				if cmd.Bool("all") {
					path = "/network/hosts"
				}
				return printEndpoint(ctx, cmd, path)
			}},
			{Name: "get", Usage: "Read a JSON API path", ArgsUsage: "PATH", Action: func(ctx context.Context, cmd *cli.Command) error {
				if cmd.NArg() != 1 {
					return errors.New("usage: hub5 get /network/ipv4/info")
				}
				path := cmd.Args().First()
				if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
					return errors.New("API path must start with one slash, for example /network/ipv4/info")
				}
				return printEndpoint(ctx, cmd, path)
			}},
			{Name: "set", Usage: "Validate or send a documented write operation (POST, PUT, PATCH, DELETE)", ArgsUsage: "METHOD PATH", Flags: []cli.Flag{
				&cli.StringFlag{Name: "body", Usage: "JSON request body"},
				&cli.StringFlag{Name: "body-file", Usage: "Read JSON request body from a file"},
				&cli.BoolFlag{Name: "apply", Usage: "Send the request (without this flag, only validate)"},
				&cli.BoolFlag{Name: "confirm-disruption", Usage: "Confirm a change the spec marks as connectivity-disrupting"},
				&cli.BoolFlag{Name: "confirm-destructive", Usage: "Confirm a change the spec marks as destructive"},
			}, Action: runSet},
			{Name: "endpoints", Usage: "List documented Hub API operations", Action: listEndpoints},
		},
	}
}

func printEndpoint(ctx context.Context, cmd *cli.Command, path string) error {
	if _, err := apispec.Validate("GET", path, nil); err != nil {
		return err
	}
	client, err := newSession(ctx, cmd)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()

	result, requestErr := client.Get(ctx, path)
	logoutCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	logoutErr := client.Logout(logoutCtx)
	if requestErr != nil && logoutErr != nil {
		return errors.Join(requestErr, fmt.Errorf("release Hub admin session: %w", logoutErr))
	}
	if requestErr != nil {
		return requestErr
	}
	if logoutErr != nil {
		return fmt.Errorf("read succeeded, but could not release the Hub admin session: %w", logoutErr)
	}
	return writeJSON(cmd.Writer, result)
}

func runSet(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 2 {
		return errors.New("usage: hub5 set METHOD PATH [--body JSON | --body-file FILE] [--apply]")
	}
	method := strings.ToUpper(cmd.Args().Get(0))
	switch method {
	case "POST", "PUT", "PATCH", "DELETE":
	default:
		return errors.New("set method must be POST, PUT, PATCH, or DELETE")
	}
	path := cmd.Args().Get(1)
	if strings.SplitN(path, "?", 2)[0] == "/network/ipv4/dhcp" {
		return errors.New("use `hub5 dhcp set` for IPv4 DHCP changes; it performs additional live range checks and requires disruption confirmation")
	}
	if cmd.IsSet("body") && cmd.IsSet("body-file") {
		return errors.New("choose either --body or --body-file")
	}
	var body []byte
	if cmd.IsSet("body") {
		body = []byte(cmd.String("body"))
	}
	if cmd.IsSet("body-file") {
		data, err := os.ReadFile(cmd.String("body-file"))
		if err != nil {
			return fmt.Errorf("read request body file: %w", err)
		}
		body = data
	}
	risk, err := apispec.Validate(method, path, body)
	if err != nil {
		return err
	}
	if !cmd.Bool("apply") {
		requirement := "add --apply to send it"
		switch risk {
		case "disruptive":
			requirement = "add --apply --confirm-disruption to send it"
		case "destructive":
			requirement = "add --apply --confirm-destructive to send it"
		}
		_, err := fmt.Fprintf(cmd.Writer, "Valid %s request for %s (risk: %s). Dry run only; %s.\n", method, path, risk, requirement)
		return err
	}
	if risk == "disruptive" && !cmd.Bool("confirm-disruption") {
		return errors.New("refusing disruptive request without --confirm-disruption")
	}
	if risk == "destructive" && !cmd.Bool("confirm-destructive") {
		return errors.New("refusing destructive request without --confirm-destructive")
	}
	client, err := newSession(ctx, cmd)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	result, requestErr := client.Request(ctx, method, path, body)
	logoutCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	logoutErr := client.Logout(logoutCtx)
	if requestErr != nil && logoutErr != nil {
		return errors.Join(requestErr, fmt.Errorf("release Hub admin session: %w", logoutErr))
	}
	if requestErr != nil {
		return requestErr
	}
	if logoutErr != nil {
		return fmt.Errorf("request succeeded, but could not release the Hub admin session: %w", logoutErr)
	}
	if len(result) == 0 {
		_, err = fmt.Fprintf(cmd.Writer, "%s %s succeeded with an empty response.\n", method, path)
		return err
	}
	return writeJSON(cmd.Writer, result)
}

func listEndpoints(_ context.Context, cmd *cli.Command) error {
	endpoints, err := apispec.Endpoints()
	if err != nil {
		return err
	}
	sort.Slice(endpoints, func(i, j int) bool {
		if endpoints[i].Path == endpoints[j].Path {
			return endpoints[i].Method < endpoints[j].Method
		}
		return endpoints[i].Path < endpoints[j].Path
	})
	for _, endpoint := range endpoints {
		if _, err := fmt.Fprintf(cmd.Writer, "%-6s %-14s %-48s %s\n", endpoint.Method, endpoint.Risk, endpoint.Path, endpoint.Summary); err != nil {
			return err
		}
	}
	return nil
}

func newSession(ctx context.Context, cmd *cli.Command) (*hub5.Client, error) {
	secret, err := password(cmd.ErrWriter)
	if err != nil {
		return nil, err
	}
	client, err := hub5.New(hub5.Options{BaseURL: cmd.String("url"), CACertFile: cmd.String("ca-cert"), InsecureTLS: cmd.Bool("insecure")})
	if err != nil {
		return nil, err
	}
	if err := client.Login(ctx, secret); err != nil {
		client.CloseIdleConnections()
		var apiErr *hub5.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == 503 {
			switch apiErr.ErrorCode {
			case "65545":
				return nil, fmt.Errorf("%w; another Hub admin session is active; log it out or wait for it to expire", err)
			case "65546":
				return nil, fmt.Errorf("%w; Virgin Media support is connected to the Hub", err)
			}
		}
		return nil, err
	}
	return client, nil
}

func password(stderr io.Writer) (string, error) {
	if value := os.Getenv("HUB5_PASSWORD"); value != "" {
		return strings.TrimRight(value, "\r\n"), nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", errors.New("set HUB5_PASSWORD or run this command in a terminal to enter the Hub admin password")
	}
	_, _ = fmt.Fprint(stderr, "Hub admin password: ")
	value, err := term.ReadPassword(int(os.Stdin.Fd()))
	_, _ = fmt.Fprintln(stderr)
	if err != nil {
		return "", fmt.Errorf("read Hub admin password: %w", err)
	}
	if len(value) == 0 {
		return "", errors.New("hub admin password cannot be empty")
	}
	return string(value), nil
}

func writeJSON(w io.Writer, data json.RawMessage) error {
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, data, "", "  "); err != nil {
		return fmt.Errorf("format Hub response: %w", err)
	}
	_, err := fmt.Fprintln(w, pretty.String())
	return err
}
