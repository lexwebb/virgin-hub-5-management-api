package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	hub5 "github.com/lexwebb/virgin-hub-5-management-api"
	cli "github.com/urfave/cli/v3"
	"golang.org/x/term"
)

// New builds the hub5 command tree.
func New() *cli.Command {
	return &cli.Command{
		Name:                  "hub5",
		Usage:                 "Read and manage a Virgin Media Hub 5 on your local network",
		Version:               "0.1.0",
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
			{Name: "dhcp", Usage: "Show IPv4 DHCP server settings", Action: func(ctx context.Context, cmd *cli.Command) error {
				return printEndpoint(ctx, cmd, "/network/ipv4/dhcp")
			}},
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
		},
	}
}

func printEndpoint(ctx context.Context, cmd *cli.Command, path string) error {
	password, err := password(cmd.ErrWriter)
	if err != nil {
		return err
	}

	client, err := hub5.New(hub5.Options{
		BaseURL:     cmd.String("url"),
		CACertFile:  cmd.String("ca-cert"),
		InsecureTLS: cmd.Bool("insecure"),
	})
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	if err := client.Login(ctx, password); err != nil {
		var apiErr *hub5.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == 503 {
			switch apiErr.ErrorCode {
			case "65545":
				return fmt.Errorf("%w; another Hub admin session is active; log it out or wait for it to expire", err)
			case "65546":
				return fmt.Errorf("%w; Virgin Media support is connected to the Hub", err)
			}
		}
		return err
	}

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
		return "", errors.New("Hub admin password cannot be empty")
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
