package integrations

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/nimbus/backend/internal/models"
)

// proxmoxSwitch hands one resource, such as a passed-through GPU, from one
// Proxmox VM to another: its actions shut down the VM that is in the way
// and start the one that is wanted. It needs an API token of its own with
// VM.Audit and VM.PowerMgmt on the two VMs, nothing more.
type proxmoxSwitch struct{}

func init() { Register(proxmoxSwitch{}) }

func (proxmoxSwitch) Kind() string { return "proxmox_switch" }

// Timing of a switch. Variables so tests can shorten them.
var (
	proxmoxSwitchPoll = 3 * time.Second
	// How long a VM gets to shut down before the switch gives up
	proxmoxSwitchWait = 150 * time.Second
	// The whole switch, with two shutdowns at worst
	proxmoxSwitchLimit = 6 * time.Minute
)

// proxmoxShutdownTimeout is what Proxmox itself waits for the guest, in seconds
const proxmoxShutdownTimeout = "120"

const (
	switchStateRunning = "switch_running"
	switchStateLast    = "switch_last"
)

// switchClaim makes "is a switch running? then this one is" one step, so
// two requests at the same moment can't both start one
var switchClaim sync.Mutex

func (proxmoxSwitch) Meta() Meta {
	vmOption := func(key, label string) Option {
		return Option{Key: key, Label: label, Placeholder: "101", Required: true, MaxLength: 9, Pattern: `[0-9]+`}
	}
	return Meta{
		Name:        "Proxmox VM switch",
		Icon:        "proxmox",
		DefaultPort: 8006,
		AuthTypes:   []string{models.IntegrationAuthToken},
		KPIs: []KPI{
			{Key: "active", Label: "Active"},
			{Key: "a", Label: "VM A"},
			{Key: "b", Label: "VM B"},
			{Key: "last", Label: "Last switch"},
		},
		Options: []Option{
			{Key: "node", Label: "Node", Placeholder: "pve", Required: true, MaxLength: 63, Pattern: `[A-Za-z0-9\-]+`},
			vmOption("vm_a", "VM A (ID)"),
			vmOption("vm_b", "VM B (ID)"),
		},
		Hint: "Use a token of its own as user@pve!tokenid=secret, with only VM.Audit and VM.PowerMgmt on the two VMs.",
		// It turns machines off
		AdminOnly: true,
	}
}

func (proxmoxSwitch) Actions() []Action {
	confirm := "The other VM is shut down first. Unsaved work in it is lost if it does not shut down cleanly."
	return []Action{
		{Key: "use_a", Label: "Switch to VM A", Confirm: confirm},
		{Key: "use_b", Label: "Switch to VM B", Confirm: confirm},
	}
}

type proxmoxVM struct {
	id     string
	name   string
	status string // running, stopped, ...
}

func (vm proxmoxVM) running() bool { return vm.status == "running" }

func (vm proxmoxVM) label() string {
	if vm.name == "" {
		return "VM " + vm.id
	}
	return vm.name
}

func proxmoxVMPath(conn *Conn, id, rest string) string {
	return "/api2/json/nodes/" + url.PathEscape(conn.Option("node")) + "/qemu/" + url.PathEscape(id) + "/status/" + rest
}

func (proxmoxSwitch) vm(ctx context.Context, conn *Conn, id string) (proxmoxVM, error) {
	var reply struct {
		Data struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"data"`
	}
	if err := getJSON(ctx, conn, proxmoxVMPath(conn, id, "current"), proxmoxAuth(conn), &reply); err != nil {
		return proxmoxVM{}, err
	}
	return proxmoxVM{id: id, name: reply.Data.Name, status: reply.Data.Status}, nil
}

// power sends start or shutdown. The task runs on in Proxmox.
func (proxmoxSwitch) power(ctx context.Context, conn *Conn, id, verb string) error {
	form := url.Values{}
	if verb == "shutdown" {
		form.Set("timeout", proxmoxShutdownTimeout)
	}
	auth := proxmoxAuth(conn)
	return doRequest(ctx, conn, http.MethodPost, proxmoxVMPath(conn, id, verb), strings.NewReader(form.Encode()),
		func(r *http.Request) {
			auth(r)
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}, nil)
}

// shutDown asks a VM to shut down and waits until it has stopped
func (p proxmoxSwitch) shutDown(ctx context.Context, conn *Conn, vm proxmoxVM) error {
	if err := p.power(ctx, conn, vm.id, "shutdown"); err != nil {
		return fmt.Errorf("%s could not be shut down: %w", vm.label(), err)
	}
	deadline := time.Now().Add(proxmoxSwitchWait)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(proxmoxSwitchPoll):
		}
		current, err := p.vm(ctx, conn, vm.id)
		if err == nil && !current.running() {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s did not shut down in time; nothing was started", vm.label())
		}
	}
}

func (p proxmoxSwitch) pair(ctx context.Context, conn *Conn) (a, b proxmoxVM, err error) {
	if a, err = p.vm(ctx, conn, conn.Option("vm_a")); err != nil {
		return a, b, err
	}
	b, err = p.vm(ctx, conn, conn.Option("vm_b"))
	return a, b, err
}

func (p proxmoxSwitch) Test(ctx context.Context, conn *Conn) error {
	if conn.Option("vm_a") == conn.Option("vm_b") {
		return errors.New("VM A and VM B must be two different VMs")
	}
	_, _, err := p.pair(ctx, conn)
	return err
}

func (p proxmoxSwitch) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	a, b, err := p.pair(ctx, conn)
	if err != nil {
		return nil, err
	}
	active := "none"
	switch {
	case a.running() && b.running():
		active = "both"
	case a.running():
		active = a.label()
	case b.running():
		active = b.label()
	}
	last := "-"
	if _, running := conn.State.Get(switchStateRunning); running {
		last = "switching…"
	} else if stored, ok := conn.State.Get(switchStateLast); ok {
		last = stored
	}
	return &Payload{
		KPIs:    map[string]any{"active": active, "a": a.status, "b": b.status, "last": last},
		KPIDefs: []KPI{{Key: "a", Label: a.label()}, {Key: "b", Label: b.label()}},
	}, nil
}

// Run starts a switch and returns at once: shutting a VM down takes
// minutes. The outcome shows as the "Last switch" number.
//
// The target is only restarted when the other VM was in its way: a VM that
// starts while the other one holds the device comes up without it, so it
// must start again to get it.
func (p proxmoxSwitch) Run(ctx context.Context, conn *Conn, action string) (string, error) {
	if action != "use_a" && action != "use_b" {
		return "", errors.New("unknown action")
	}
	if conn.Option("vm_a") == conn.Option("vm_b") {
		return "", errors.New("VM A and VM B must be two different VMs")
	}
	switchClaim.Lock()
	_, running := conn.State.Get(switchStateRunning)
	if !running {
		conn.State.Set(switchStateRunning, action)
	}
	switchClaim.Unlock()
	if running {
		return "", errors.New("a switch is still running")
	}
	started := false
	defer func() {
		// Nothing was started: the claim goes
		if !started {
			conn.State.Delete(switchStateRunning)
		}
	}()

	target, other, err := p.pair(ctx, conn)
	if err != nil {
		return "", err
	}
	if action == "use_b" {
		target, other = other, target
	}
	if target.running() && !other.running() {
		return target.label() + " is already the active one.", nil
	}

	started = true
	go func() {
		// On its own context: the request that asked for it is long gone
		switchCtx, cancel := context.WithTimeout(context.Background(), proxmoxSwitchLimit)
		defer cancel()
		outcome := p.doSwitch(switchCtx, conn, target, other)
		conn.State.Set(switchStateLast, outcome)
		conn.State.Delete(switchStateRunning)
	}()
	return "Switching to " + target.label() + ". This takes a few minutes; see \"Last switch\".", nil
}

// doSwitch does the work of Run and describes how it went
func (p proxmoxSwitch) doSwitch(ctx context.Context, conn *Conn, target, other proxmoxVM) (outcome string) {
	defer func() {
		if r := recover(); r != nil {
			outcome = fmt.Sprintf("failed: %v", r)
		}
	}()
	stamp := func(text string) string { return time.Now().Format("15:04") + " " + text }

	if other.running() {
		if err := p.shutDown(ctx, conn, other); err != nil {
			return stamp("failed: " + err.Error())
		}
		// It was running without the device: it needs a fresh start
		if target.running() {
			if err := p.shutDown(ctx, conn, target); err != nil {
				return stamp("failed: " + err.Error())
			}
		}
	}
	if err := p.power(ctx, conn, target.id, "start"); err != nil {
		return stamp(fmt.Sprintf("failed: %s could not be started: %v", target.label(), err))
	}
	return stamp(target.label() + " started")
}
