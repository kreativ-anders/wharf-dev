package elevate

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type systemElevator struct{}

// RequestElevatedRun goes through /usr/bin/env because pkexec clears the
// environment of the program it starts.
func (systemElevator) RequestElevatedRun(program string, args []string, env []string) error {
	argv := append(append([]string{"/usr/bin/env"}, env...), program)
	if err := pkexec(append(argv, args...)...); err != nil {
		return fmt.Errorf("elevated run of %s: %w", program, err)
	}
	return nil
}

// pkexecPaths is where distributions put pkexec; the last one is NixOS.
var pkexecPaths = []string{"/usr/bin/pkexec", "/bin/pkexec", "/run/wrappers/bin/pkexec"}

// findPkexec does not search the PATH: a program placed there under this name
// could ask for the password in Wharf's place.
func findPkexec(paths []string) (string, error) {
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return p, nil
		}
	}
	return "", errors.New("pkexec is not installed — install polkit with your package manager, then try again")
}

func pkexec(argv ...string) error {
	bin, err := findPkexec(pkexecPaths)
	if err != nil {
		return err
	}
	cmd := exec.Command(bin, argv...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 126 {
			return ErrDeclined
		}
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// TrustAuthority has mkcert add the authority to the system's trust store,
// with administrator rights.
func (s systemElevator) TrustAuthority(mkcert, caRoot string) error {
	return s.RequestElevatedRun(mkcert, []string{"-install"}, mkcertTrustEnv(caRoot))
}

// unprivilegedPortStart is the lowest port Linux lets a process without
// administrator rights listen on; 1024 unless someone lowered it.
const unprivilegedPortStart = "/proc/sys/net/ipv4/ip_unprivileged_port_start"

// lowPortsAllowed reports whether the front door can listen on port 80
// without a prompt.
func lowPortsAllowed() bool {
	if os.Geteuid() == 0 {
		return true
	}
	b, err := os.ReadFile(unprivilegedPortStart)
	if err != nil {
		// INFO: Kernels before 4.11 have no such setting and nothing to lower;
		// the webserver's own bind error says what went wrong.
		return true
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	return err != nil || n <= 80
}

// AllowLowPorts lowers the port limit to 80, now and after every reboot.
func (systemElevator) AllowLowPorts() error {
	if lowPortsAllowed() {
		return nil
	}
	// INFO: A sysctl rather than a capability on the webserver binary: it holds
	// for nginx and Apache alike, a distribution's Apache included, and
	// survives every update of either (dev/architecture.md §4c).
	script := "printf 'net.ipv4.ip_unprivileged_port_start = 80\\n' > /etc/sysctl.d/60-wharf.conf" +
		" && echo 80 > " + unprivilegedPortStart
	if err := pkexec("/bin/sh", "-c", script); err != nil {
		if errors.Is(err, ErrDeclined) {
			return err
		}
		return fmt.Errorf("allow ports from 80: %w", err)
	}
	return nil
}
