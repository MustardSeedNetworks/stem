// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"cmp"
	"os"
	"path/filepath"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/apierr/classify"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
)

// osCause is an error of the operating system as an operator sees it, in Stem's own texts,
// or nil when roots does not recognize it. The error itself goes to the log.
func osCause(err error) *apierr.Error {
	cause := classify.Cause(err)
	if cause == nil || cause.Text == nil {
		return cause
	}
	why, ok := osFailure(*cause.Text)
	if !ok {
		return cause
	}
	return refuseFor(cause.Code, why).WithCause(err)
}

// osFailure is a cause of roots classify in Stem's texts. They differ by what the error
// names, and take from the platform the command that looks further.
func osFailure(cause apierr.Text) (i18n.Failure, bool) {
	value := func(name string) string {
		text, _ := cause.Values[name].(string)
		return text
	}
	goos := value("os")
	about := func(name string, named, unnamed i18n.Refusal, command string) (i18n.Failure, bool) {
		values := map[string]any{}
		if command != "" {
			values["command"] = command
		}
		if value(name) == "" {
			return unnamed.With(values), true
		}
		values[name] = value(name)
		return named.With(values), true
	}
	switch cause.Code {
	case classify.TextAddressInUse:
		return about("address", i18n.RefusedOSAddressInUse, i18n.RefusedOSAddressInUseUnnamed,
			portOwnerCommand(goos, value("port")))
	case classify.TextAddressNotAssigned:
		return about("address", i18n.RefusedOSAddressNotAssigned, i18n.RefusedOSAddressNotAssignedUnnamed,
			forPlatform(goos, "ip -br addr", "ifconfig", "powershell Get-NetIPAddress"))
	case classify.TextReadOnly:
		return about("path", i18n.RefusedOSReadOnly, i18n.RefusedOSReadOnlyUnnamed, "")
	case classify.TextAccessDenied:
		list := "ls -ld " + value("path")
		return about("path", i18n.RefusedOSAccessDenied, i18n.RefusedOSAccessDenied,
			forPlatform(goos, list, list, `icacls "`+value("path")+`"`))
	case classify.TextNoCapturePrivilege:
		return noCapturePrivilege(goos), true
	case classify.TextInterfaceMissing:
		return i18n.RefusedOSInterfaceMissing.With(map[string]any{
			"command": forPlatform(goos, "ip -br link", "ifconfig -l", "powershell Get-NetAdapter"),
		}), true
	case classify.TextNoRoute:
		host := cmp.Or(value("host"), "<address>")
		return about("host", i18n.RefusedOSNoRoute, i18n.RefusedOSNoRouteUnnamed, forPlatform(goos,
			"ip route get "+host, "route -n get "+host, "powershell Find-NetRoute -RemoteIPAddress "+host))
	case classify.TextConnectionRefused:
		return about("address", i18n.RefusedOSConnectionRefused, i18n.RefusedOSConnectionRefusedUnnamed, "")
	case classify.TextTimeout:
		return about("address", i18n.RefusedOSTimeout, i18n.RefusedOSTimeoutUnnamed, "")
	case classify.TextNotFound:
		return about("path", i18n.RefusedOSNotFound, i18n.RefusedOSNotFound, "")
	default:
		return i18n.Failure{}, false
	}
}

func noCapturePrivilege(goos string) i18n.Failure {
	program, err := os.Executable()
	if err != nil {
		program = "<path-to-stem>"
	}
	switch goos {
	case "windows":
		return i18n.RefusedOSNoCaptureWindows.With(nil)
	case "darwin":
		return i18n.RefusedOSNoCaptureMacos.With(map[string]any{"command": "sudo " + filepath.Base(program)})
	default:
		return i18n.RefusedOSNoCaptureLinux.With(map[string]any{
			"command": "sudo setcap cap_net_raw,cap_net_admin+eip " + program,
		})
	}
}

func portOwnerCommand(goos, port string) string {
	if port == "" {
		return forPlatform(goos, "sudo ss -ltnup", "sudo lsof -nP -iTCP -sTCP:LISTEN", "netstat -ano")
	}
	return forPlatform(goos,
		"sudo ss -ltnup 'sport = :"+port+"'", "sudo lsof -nP -i :"+port, "netstat -ano | findstr :"+port)
}

func forPlatform(goos, linux, darwin, windows string) string {
	switch goos {
	case "windows":
		return windows
	case "darwin":
		return darwin
	default:
		return linux
	}
}
