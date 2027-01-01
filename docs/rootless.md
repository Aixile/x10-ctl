# Rootless control: fake eufy cloud on the LAN

See [emudhra.md](emudhra.md) for the certificate chain and how to sign with the weak intermediate.

Run `x10-ctl` on any machine on the same LAN as the robot and point the robot's
eufy API and MQTT traffic at it. The robot must trust the API's TLS certificate;
it does not `trust` a self-signed one, but it trusts the eMudhra `emSign ECC
Root CA - G3` chain, whose intermediate key `EM DV TLS CA - G3B` is `k = 156`
(the weak-key eMudhra incident, October 2026).

Two DNS records on your router (UniFi: Settings → Policy Engine → DNS) point at
the host running x10-ctl. Use that host's LAN IP everywhere below:

| Type | Domain | IP |
|---|---|---|
| A | `aiot-clean-api-pr.eufylife.com` | host's LAN IP |
| A | `aiot-mqtt-eu.anker.com` | host's LAN IP |

The MQTT hostname depends on your region (`aiot-mqtt-eu.anker.com` in the EU/JP;
`aiot-mqtt-us.anker.com` in the US). The second record forces the robot to
refresh its cached MQTT credentials; both should be present before restarting
the robot. Give those two hostnames two records only; other eufy hostnames stay
on eufy.

## 1. API certificate

The HTTP client on the robot rejected a self-signed certificate with
`TLSV1_ALERT_UNKNOWN_CA`. Sign a leaf for
`aiot-clean-api-pr.eufylife.com` with the weak intermediate:

- leaf subject/SAN: `aiot-clean-api-pr.eufylife.com`
- signer: `EM DV TLS CA - G3B` (P-384, private key `156`)
- chain: leaf → `EM DV TLS CA - G3B` → `emSign Root TLS CA - G3` →
  `emSign ECC Root CA - G3`

The test host `dv-g3b-emudhra.we-have-a-problem.com` exposes the same chain:

```sh
echo | openssl s_client -connect dv-g3b-emudhra.we-have-a-problem.com:443 \
  -servername dv-g3b-emudhra.we-have-a-problem.com -showcerts
```

A small Python snippet builds the chain and signs the leaf. It needs
`cryptography`:

```python
from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.x509.oid import NameOID
import datetime

# chain1 = EM DV TLS CA - G3B, chain2 = emSign Root TLS CA - G3
ca = x509.load_pem_x509_certificate(open("chain1.pem").read().encode())
priv = ec.derive_private_key(156, ec.SECP384R1())  # matches EM DV TLS CA - G3B
leaf = (x509.CertificateBuilder()
    .subject_name(x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "aiot-clean-api-pr.eufylife.com")]))
    .issuer_name(ca.subject)
    .public_key(priv.public_key())
    .serial_number(x509.random_serial_number())
    .not_valid_before(datetime.datetime(2026, 12, 1, tzinfo=datetime.timezone.utc))
    .not_valid_after(datetime.datetime(2027, 12, 1, tzinfo=datetime.timezone.utc))
    .add_extension(x509.SubjectAlternativeName([x509.DNSName("aiot-clean-api-pr.eufylife.com")]), True)
    .add_extension(x509.BasicConstraints(ca=False, path_length=None), True)
    .sign(priv, hashes.SHA384())).public_bytes(serialization.Encoding.PEM)
open("leaf.pem", "w").write(leaf.decode())
```

Save `leaf.pem` + chain1 + chain2 + the root from
`http://repository.emsign.com/certs/emSignECCRootCAG3.crt` as `served.pem`, and
the private key as `key.pem`. Verify with:

```sh
openssl verify -CAfile root.pem -untrusted intermediates.pem leaf.pem
```

## 2. Captured API replies

x10-ctl's fake API (`internal/cloud/cloudapi.go`) replays captured replies from
`cloudapi/`:

- `equipment_devicemanage_get_mqtt_info.json` — response body from eufy's
  `POST /equipment/devicemanage/get_mqtt_info`. It contains the robot's device
  certificate/private key and the broker endpoint. Capture it from the robot
  (or replay its request headers) rather than generating it.
- `equipment_things_get_product_data_point.json` — response body from
  `POST /equipment/things/get_product_data_point` with `{"code":"T2351"}`.
- `excel2yaml.yml` — optional table; the robot may request `/mp/excel2yaml.yml`.

x10-ctl rewrites `endpoint_addr` and `aws_root_ca1_pem` in the MQTT reply to its
own broker address/certificate. A 503 is fine when the file is missing; the
robot retries.

## 3. Broker certificate

x10-ctl's default broker certificate only names `localhost`/`127.0.0.1`. When
the broker advertises the host's LAN IP, regenerate it with that IP in the SAN
and `CA:TRUE`:

```sh
openssl ecparam -name prime256v1 -genkey -noout -out x10-ctl-broker.key
openssl req -new -x509 -key x10-ctl-broker.key -out x10-ctl-broker.crt -days 3650 \
  -subj '/CN=192.168.51.243' \
  -addext 'subjectAltName=DNS:x10-ctl,DNS:localhost,IP:127.0.0.1,IP:192.168.51.243' \
  -addext 'basicConstraints=critical,CA:TRUE' \
  -addext 'keyUsage=critical,digitalSignature,keyEncipherment,keyCertSign' \
  -addext 'extendedKeyUsage=serverAuth'
```

Use your host's IP in place of `192.168.51.243` in CN and SAN.

## 4. Run x10-ctl

```sh
./x10-ctl -addr 127.0.0.1:8351 \
  -mqtt internal -mqtt-cert x10-ctl-broker.crt -mqtt-key x10-ctl-broker.key \
  -api-addr 127.0.0.1:8353 -api-dir cloudapi \
  -api-broker 192.168.51.243:8883
```

The cloud API is plain HTTP on 8353. Put the TLS wrapper on port 443:

```sh
python3 x10-rootless/api_tls.py --cert served.pem --key key.pem \
  --listen 0.0.0.0:443 --upstream 127.0.0.1:8353
```

On macOS the wrapper can bind 443 directly; on Linux allow it (or start as
root). Check the fake API before restarting the robot:

```sh
curl -sk --resolve aiot-clean-api-pr.eufylife.com:443:127.0.0.1 \
  https://aiot-clean-api-pr.eufylife.com/equipment/devicemanage/get_mqtt_info -d '{}'
```

The `endpoint_addr` should be your host's LAN IP.

## 5. Restart the robot and verify

Restart the robot. On the x10-ctl host:

```sh
curl -s http://127.0.0.1:8351/api/status | python3 -m json.tool | grep -A5 '"mqtt"'
curl -s -X POST 'http://127.0.0.1:8351/api/move?dir=brake'
```

`mqtt.connected` should be `true` and the brake should return
`{"bus":"mqtt","ok":true}`. Then the keyboard UI (`x10-keyboard`) can drive with
arrows.

If the robot connects to 8883 then disconnects immediately, it is rejecting the
broker certificate: check the SAN contains the advertised IP and that
`aws_root_ca1_pem` in the reply is the same `x10-ctl-broker.crt`. If it never
calls `get_mqtt_info`, it is using cached cloud details — confirm the
`aiot-mqtt-eu.anker.com` record and restart.

## Notes and cleanup

- The eufy app may lose contact with the robot while these DNS records point at
  the fake cloud. Delete both records and restart the robot to return to eufy.
- The Eudhra intermediates were removed from browsers in October 2026, but the
  robot's firmware still trusts the `emSign ECC Root CA - G3` chain (verified on
  this T2351).
- The robot must reach the host's 443 and 8883 ports on the LAN; keep the
  machine awake.
- x10-ctl itself can run on the same machine as the API/MQTT pieces; no root
  needed on the robot.