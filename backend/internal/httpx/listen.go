package httpx

import (
	"errors"
	"fmt"
	"net"
	"syscall"
)

// wsaeAddrInUse is Windows' "only one usage of each socket address" error.
const wsaeAddrInUse syscall.Errno = 10048

// Listen takes the API's port before any other start-up work. When another program already uses the
// port, it stops with a message saying what to do and leaves that program alone.
func Listen(addr string) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err == nil {
		return ln, nil
	}
	if addrInUse(err) {
		return nil, fmt.Errorf("port %s is already used by another program, which was left running: stop that program or set HTTP_ADDR in backend\\.env to a free port, for example :8081, and API_URL in frontend\\.env.local to match", addr)
	}
	return nil, fmt.Errorf("cannot listen on %s (HTTP_ADDR): %w", addr, err)
}

func addrInUse(err error) bool {
	var errno syscall.Errno
	return errors.As(err, &errno) && (errno == syscall.EADDRINUSE || errno == wsaeAddrInUse)
}
