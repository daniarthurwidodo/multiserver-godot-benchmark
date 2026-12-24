"""Listen addresses in the form of the Go servers: `:9000` or `127.0.0.1:9000`."""


def parse_address(address):
    """Return (host, port). The host is "" when the address has no host."""
    host, separator, port_text = address.rpartition(":")
    if not separator or not port_text.isdigit():
        raise ValueError(f"address {address!r} must look like host:port or :port")
    return host.strip("[]"), int(port_text)
