# Network proxy

Settings → Network offers Follow system, Custom and Off. Edit the form and click
Apply proxy to save it. Test connection uses the draft without saving it and sends
an HTTPS request to `https://www.gstatic.com/generate_204`; it checks only that
destination and does not send Agent credentials.

## Scope and lifetime

- The setting applies to new **local** terminals and every program they launch,
  including Agents launched from the UI or typed into a shell. Existing processes
  retain their environment and must be reopened.
- Both lowercase and uppercase `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY` and
  `NO_PROXY` variables are replaced after inherited, configured and launch-time
  environment values. Off removes inherited proxy routes. Shell startup files
  can still override them; individual programs must support these variables.
- Application HTTP requests for favicons, ad-blocking lists and server updates
  use the same policy. A changed policy gets a new connection pool; requests
  already in flight finish with their original policy.
- Browser page traffic, the native desktop updater, SSH connections and remote
  install scripts are separate. Local settings are not forwarded to remote
  hosts. A remote daemon uses its own host's configuration.

## Modes

- **Follow system:** macOS reads manual HTTP, HTTPS and SOCKS settings through
  `/usr/sbin/scutil --proxy`. Detection is cached for at most five seconds;
  Refresh forces another read in the desktop process. A disabled system proxy
  means direct connections, even if the parent process has proxy variables.
- On Linux and Windows, this mode reads proxy environment variables. Native
  system-proxy discovery on those platforms is not implemented and the UI says so.
- **Custom:** `http://`, `https://`, `socks5://` and `socks5h://` with an explicit
  port. Proxy credentials, paths and query strings are rejected. macOS system
  HTTPS proxy entries use HTTP CONNECT, not an assumed TLS connection to the proxy.
- **Off:** application HTTP requests connect directly; new panes have no proxy
  route variables injected.

PAC/WPAD is unsupported. Detection and invalid-configuration errors are reported
instead of silently substituting a direct route. A new terminal cannot launch
with an unresolved proxy policy; choose Custom or Off if the system uses PAC.
The existing application and already-running terminals remain unchanged.

## Bypass

Comma-separated domain names, IP addresses and CIDRs are supported. `*.local`
matches subdomains; `example.com` matches that domain and its subdomains. Local
loopback addresses (`localhost`, `127.0.0.0/8`, `::1`) are always included.

macOS system exceptions are merged with custom exclusions. The system's
ExcludeSimpleHostnames flag is honored by application HTTP requests; that flag
has no portable environment-variable equivalent, so child programs may differ.
NO_PROXY syntax and SOCKS support also depend on each program. This feature
configures cooperative clients; it does not intercept all network traffic.

## Implementation references

- [Apple SystemConfiguration proxy dictionary](https://developer.apple.com/documentation/systemconfiguration/scdynamicstorecopyproxies(_:))
- [Go HTTP Transport](https://pkg.go.dev/net/http#Transport)
- [Existing x/net httpproxy bypass implementation](https://pkg.go.dev/golang.org/x/net/http/httpproxy)

`internal/netproxy` owns detection, validation, environment replacement and HTTP
transports. `internal/settings` registers its config reader at process startup to
avoid a dependency cycle through download packages. It does not change the OS
proxy or write shell profiles. Tests use local HTTP, CONNECT and SOCKS servers
and a real PTY child; they do not call live Agent services.
