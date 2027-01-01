#!/usr/bin/env python3
"""TLS wrapper: serve the eMudhra-signed API certificate on :443 and forward
plain HTTP requests to x10-ctl's fake cloud API.

Usage:
  python3 api_tls.py --cert served.pem --key leaf.key --upstream 127.0.0.1:8353
"""
import argparse
import socket
import ssl
import threading
import time


def log(*a):
    print(time.strftime("%H:%M:%S"), *a, flush=True)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--cert", required=True, help="leaf followed by intermediate certs")
    ap.add_argument("--key", required=True)
    ap.add_argument("--listen", default="0.0.0.0:443")
    ap.add_argument("--upstream", default="127.0.0.1:8353")
    args = ap.parse_args()

    host, port = args.listen.rsplit(":", 1)
    host, port = host or "0.0.0.0", int(port)
    up_host, up_port = args.upstream.rsplit(":", 1)
    up = (up_host, int(up_port))

    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    ctx.load_cert_chain(args.cert, args.key)
    ctx.minimum_version = ssl.TLSVersion.TLSv1_2

    def serve(c, ip):
        try:
            c.settimeout(20)
            c = ctx.wrap_socket(c, server_side=True)
            req = b""
            while b"\r\n\r\n" not in req:
                d = c.recv(65536)
                if not d:
                    break
                req += d
            if not req:
                return
            lines = req.split(b"\r\n")[0].split()
            u = socket.create_connection(up, 5)
            u.settimeout(20)
            u.sendall(req)
            while True:
                d = u.recv(65536)
                if not d:
                    break
                c.sendall(d)
            u.close()
            c.close()
        except Exception as e:
            log("error", ip, repr(e))

    s = socket.socket()
    s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    s.bind((host, port))
    s.listen(50)
    log("TLS wrapper listening on %s:%d -> %s:%d" % (host, port, up[0], up[1]))
    while True:
        c, a = s.accept()
        threading.Thread(target=serve, args=(c, a[0]), daemon=True).start()


if __name__ == "__main__":
    main()