# Network proxy

This package owns proxy validation, bypass rules, system detection, child-process
environments and HTTP transports. It does not import application settings or
change OS settings. Settings registers a configuration source at process startup.
Platform detection lives in `system_*.go`; tests use local servers and fixtures.

macOS supports manual system proxies. PAC/WPAD is reported as unsupported.
Other platforms follow proxy environment variables until native detection exists.
