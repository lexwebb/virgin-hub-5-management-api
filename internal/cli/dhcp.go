package cli

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"

	hub5 "github.com/lexwebb/virgin-hub-5-management-api"
	"github.com/urfave/cli/v3"
)

type dhcpChange struct {
	Field string `json:"field"`
	From  any    `json:"from"`
	To    any    `json:"to"`
}

func runDHCPSet(ctx context.Context, cmd *cli.Command) error {
	if cmd.Bool("enable") && cmd.Bool("disable") {
		return errors.New("choose either --enable or --disable")
	}
	requested := false
	for _, name := range []string{"start-address", "end-address", "subnet-mask", "lease-seconds", "enable", "disable"} {
		requested = requested || cmd.IsSet(name)
	}
	if !requested {
		return errors.New("provide at least one DHCP setting to change")
	}

	client, err := newSession(ctx, cmd)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()

	current, err := client.IPv4DHCP(ctx)
	if err != nil {
		return logoutAfterError(client, err)
	}
	proposed := hub5.IPv4DHCPConfig{
		Enable:     current.Enable,
		MinAddress: current.MinAddress,
		MaxAddress: current.MaxAddress,
		SubnetMask: current.SubnetMask,
		LeaseTime:  current.LeaseTime,
	}
	if cmd.IsSet("start-address") {
		proposed.MinAddress = cmd.String("start-address")
	}
	if cmd.IsSet("end-address") {
		proposed.MaxAddress = cmd.String("end-address")
	}
	if cmd.IsSet("subnet-mask") {
		proposed.SubnetMask = cmd.String("subnet-mask")
	}
	if cmd.IsSet("lease-seconds") {
		proposed.LeaseTime = cmd.Int("lease-seconds")
	}
	if cmd.Bool("enable") {
		proposed.Enable = true
	}
	if cmd.Bool("disable") {
		proposed.Enable = false
	}
	if err := validateDHCP(proposed, current); err != nil {
		return logoutAfterError(client, err)
	}

	changes := diffDHCP(current, proposed)
	if len(changes) == 0 {
		if err := logoutAfterError(client, nil); err != nil {
			return err
		}
		_, err := fmt.Fprintln(cmd.Writer, "No DHCP settings would change.")
		return err
	}

	disruptive := false
	for _, change := range changes {
		if change.Field != "leaseTime" {
			disruptive = true
			break
		}
	}
	preview := struct {
		Changes             []dhcpChange `json:"changes"`
		ConnectivityWarning string       `json:"connectivityWarning,omitempty"`
	}{Changes: changes}
	if disruptive {
		preview.ConnectivityWarning = "Changing the DHCP pool, subnet mask, or server state can briefly interrupt connectivity and may delete port-forward, port-filter, DMZ, and DHCP reservation rules."
	}
	if err := writeJSON(cmd.Writer, mustJSON(preview)); err != nil {
		return logoutAfterError(client, err)
	}
	if !cmd.Bool("apply") {
		if err := logoutAfterError(client, nil); err != nil {
			return err
		}
		if disruptive {
			_, err := fmt.Fprintln(cmd.Writer, "Dry run only. Review the warning; use --apply --confirm-disruption to send this update.")
			return err
		}
		_, err := fmt.Fprintln(cmd.Writer, "Dry run only. Use --apply to send this update.")
		return err
	}
	if disruptive && !cmd.Bool("confirm-disruption") {
		return logoutAfterError(client, errors.New("refusing disruptive DHCP update without --confirm-disruption"))
	}

	if err := client.SetIPv4DHCP(ctx, proposed); err != nil {
		return logoutAfterError(client, fmt.Errorf("DHCP update request failed; if connectivity dropped, check the Hub's settings before retrying: %w", err))
	}
	logoutErr := logout(client)
	if logoutErr != nil {
		return fmt.Errorf("DHCP update was accepted, but the admin session could not be released: %w", logoutErr)
	}
	_, err = fmt.Fprintln(cmd.Writer, "Hub accepted the DHCP update. Run `hub5 dhcp` after the Hub settles to verify it.")
	return err
}

func validateDHCP(config hub5.IPv4DHCPConfig, current hub5.IPv4DHCPSettings) error {
	start, err := netip.ParseAddr(config.MinAddress)
	if err != nil || !start.Is4() {
		return fmt.Errorf("invalid DHCP start address %q; use an IPv4 address", config.MinAddress)
	}
	end, err := netip.ParseAddr(config.MaxAddress)
	if err != nil || !end.Is4() {
		return fmt.Errorf("invalid DHCP end address %q; use an IPv4 address", config.MaxAddress)
	}
	if start.Compare(end) > 0 {
		return errors.New("DHCP start address must be before or equal to the end address")
	}
	if config.LeaseTime < 120 || config.LeaseTime > 604800 {
		return errors.New("DHCP lease must be between 120 and 604800 seconds")
	}
	maskIP := net.ParseIP(config.SubnetMask).To4()
	if maskIP == nil {
		return fmt.Errorf("invalid subnet mask %q", config.SubnetMask)
	}
	prefixBits, totalBits := net.IPMask(maskIP).Size()
	if totalBits != 32 || prefixBits < 1 || prefixBits > 30 {
		return errors.New("subnet mask must be contiguous and leave usable IPv4 host addresses")
	}
	startNum, endNum := ipv4Number(start), ipv4Number(end)
	var networkPrefix netip.Prefix
	var gateway netip.Addr
	for _, allowed := range current.AllowedIPs {
		candidate, parseErr := netip.ParseAddr(allowed.IP)
		if parseErr != nil || !candidate.Is4() {
			continue
		}
		prefix := netip.PrefixFrom(candidate, prefixBits).Masked()
		if prefix.Contains(start) && prefix.Contains(end) {
			networkPrefix, gateway = prefix, candidate
			break
		}
	}
	if !networkPrefix.IsValid() {
		return errors.New("DHCP pool must fit within one of the Hub's allowed LAN subnets using the proposed mask")
	}
	networkNum := ipv4Number(networkPrefix.Addr())
	hostMask := ^uint32(0) >> prefixBits
	broadcastNum := networkNum | hostMask
	if startNum <= networkNum || endNum >= broadcastNum {
		return errors.New("DHCP pool cannot include the subnet network or broadcast address")
	}
	if startNum <= ipv4Number(gateway) && ipv4Number(gateway) <= endNum {
		return errors.New("DHCP pool cannot include the Hub's LAN address")
	}
	for _, blocked := range current.BlockedIPs {
		ip, parseErr := netip.ParseAddr(blocked.IP)
		blockedMask := net.ParseIP(blocked.Mask).To4()
		if parseErr != nil || !ip.Is4() || blockedMask == nil {
			return errors.New("hub returned an invalid blocked-IP range; refusing to guess whether the DHCP pool overlaps it")
		}
		bits, total := net.IPMask(blockedMask).Size()
		if total != 32 {
			return errors.New("hub returned a non-contiguous blocked-IP mask; refusing to guess whether the DHCP pool overlaps it")
		}
		blockedPrefix := netip.PrefixFrom(ip, bits).Masked()
		blockedStart := ipv4Number(blockedPrefix.Addr())
		blockedEnd := blockedStart | (^uint32(0) >> bits)
		if blockedStart <= endNum && blockedEnd >= startNum {
			return fmt.Errorf("DHCP pool overlaps Hub-blocked range %s/%d", blockedPrefix.Addr(), blockedPrefix.Bits())
		}
	}
	return nil
}

func diffDHCP(current hub5.IPv4DHCPSettings, proposed hub5.IPv4DHCPConfig) []dhcpChange {
	var changes []dhcpChange
	add := func(field string, from, to any, changed bool) {
		if changed {
			changes = append(changes, dhcpChange{Field: field, From: from, To: to})
		}
	}
	add("enabled", current.Enable, proposed.Enable, current.Enable != proposed.Enable)
	add("startAddress", current.MinAddress, proposed.MinAddress, current.MinAddress != proposed.MinAddress)
	add("endAddress", current.MaxAddress, proposed.MaxAddress, current.MaxAddress != proposed.MaxAddress)
	add("subnetMask", current.SubnetMask, proposed.SubnetMask, current.SubnetMask != proposed.SubnetMask)
	add("leaseTime", current.LeaseTime, proposed.LeaseTime, current.LeaseTime != proposed.LeaseTime)
	return changes
}

func ipv4Number(address netip.Addr) uint32 {
	bytes := address.As4()
	return binary.BigEndian.Uint32(bytes[:])
}

func mustJSON(value any) json.RawMessage {
	data, _ := json.Marshal(value)
	return data
}

func logoutAfterError(client *hub5.Client, err error) error {
	logoutErr := logout(client)
	if err != nil && logoutErr != nil {
		return errors.Join(err, fmt.Errorf("release Hub admin session: %w", logoutErr))
	}
	if err != nil {
		return err
	}
	return logoutErr
}

func logout(client *hub5.Client) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	return client.Logout(ctx)
}
