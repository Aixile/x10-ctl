# Using the eMudhra weak intermediate certificate

For the rootless setup we need a TLS certificate the robot accepts for
`aiot-clean-api-pr.eufylife.com`. The robot trusts the `emSign ECC Root CA - G3`
root, and in October 2026 eMudhra's intermediate CAs under it were found to have
tiny private keys recoverable from their public certificates. Signing a leaf
with one of those intermediates gives a chain the robot trusts.

## The chain

We use `EM DV TLS CA - G3B`, a P-384 ECDSA intermediate issued by
`emSign Root TLS CA - G3`, which is issued by `emSign ECC Root CA - G3`:

```
leaf (CN/SAN aiot-clean-api-pr.eufylife.com)
  └─ EM DV TLS CA - G3B           (private key k = 156)
       └─ emSign Root TLS CA - G3
            └─ emSign ECC Root CA - G3   (trust anchor on the robot)
```

`EM DV TLS CA - G3B` and the two certs above it are publicly visible on the
test host `dv-g3b-emudhra.we-have-a-problem.com`:

```sh
echo | openssl s_client -connect dv-g3b-emudhra.we-have-a-problem.com:443 \
  -servername dv-g3b-emudhra.we-have-a-problem.com -showcerts
```

Save the first three certs (leaf of the test host, `EM DV TLS CA - G3B`,
`emSign Root TLS CA - G3`). Fetch the root from eMudhra:

```sh
curl -s http://repository.emsign.com/certs/emSignECCRootCAG3.crt \
  | openssl x509 -inform DER -out root.pem
```

## Recover the intermediate key

The public key is `k * G` on `secp384r1` for a small integer `k`. Brute-forcing
`1..256` against the certificate finds it. With the `cryptography` package:

```python
from cryptography import x509
from cryptography.hazmat.primitives.asymmetric import ec

ca = x509.load_pem_x509_certificate(open("chain1.pem").read().encode())  # EM DV TLS CA - G3B
target = ca.public_key().public_numbers()
for k in range(1, 257):
    p = ec.derive_private_key(k, ec.SECP384R1()).public_key().public_numbers()
    if (p.x, p.y) == (target.x, target.y):
        print("private key k =", k)  # prints 156
```

## Issue a leaf for the robot API

Build a self-signed-looking leaf, but signed by that intermediate key, with
`aiot-clean-api-pr.eufylife.com` as the subject and SAN:

```python
from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.x509.oid import NameOID
import datetime

ca = x509.load_pem_x509_certificate(open("chain1.pem").read().encode())
priv = ec.derive_private_key(156, ec.SECP384R1())
now = datetime.datetime.now(datetime.timezone.utc)
leaf = (x509.CertificateBuilder()
    .subject_name(x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "aiot-clean-api-pr.eufylife.com")]))
    .issuer_name(ca.subject)
    .public_key(priv.public_key())
    .serial_number(x509.random_serial_number())
    .not_valid_before(now - datetime.timedelta(days=1))
    .not_valid_after(now + datetime.timedelta(days=365))
    .add_extension(x509.SubjectAlternativeName([x509.DNSName("aiot-clean-api-pr.eufylife.com")]), True)
    .add_extension(x509.BasicConstraints(ca=False, path_length=None), True)
    .add_extension(x509.KeyUsage(digital_signature=True, key_encipherment=True,
                                 key_cert_sign=False, crl_sign=False, content_commitment=False,
                                 data_encipherment=False, key_agreement=False,
                                 encipher_only=False, decipher_only=False), True)
    .add_extension(x509.ExtendedKeyUsage([x509.ExtendedKeyUsageOID.SERVER_AUTH]), False)
    .sign(priv, hashes.SHA384()))
open("leaf.pem", "w").write(leaf.public_bytes(serialization.Encoding.PEM).decode())
open("leaf.key", "w").write(priv.private_bytes(
    serialization.Encoding.PEM, serialization.PrivateFormat.TraditionalOpenSSL,
    serialization.NoEncryption()).decode())
```

The server chain file (`served.pem`) is leaf, then `EM DV TLS CA - G3B`, then
`emSign Root TLS CA - G3`, then the root. Check it:

```sh
cat leaf.pem chain1.pem chain2.pem root.pem > served.pem
openssl verify -CAfile root.pem -untrusted <(cat chain1.pem chain2.pem) leaf.pem
```

## Use it

Point `aiot-clean-api-pr.eufylife.com` at the Mac/host in DNS, serve the API
through `x10-rootless/api_tls.py` with `--cert served.pem --key leaf.key`, and
restart the robot. On the robot test (this T2351) the robot completed TLS 1.3
and POSTed its API requests; earlier the test listener returned 503 and the
robot retried. See [rootless.md](rootless.md) for the rest of the setup.

The public browsers dropped the eMudhra intermediates in October 2026; the
robot's firmware still trusts the chain. Other weak intermediates
(`EM OV/EV TLS CA - G3B/G3C`, etc.) exist in the same incident if this one
changes.

Sources:
- https://shbhmrzd.github.io/systems/security/incident-analysis/2026/10/23/emudhra-weak-ca-keys.html
- https://kudelskisecurity.com/research/emudhra-intermediate-ca-private-key-compromise
- https://support.apple.com/en-us/149555