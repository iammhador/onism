#!/data/data/com.termux/files/usr/bin/bash
# Run by termux-job-scheduler about every 15 minutes: sync ciphertext (only
# if the credentials are cached from an unlock since the phone started) and
# show reminder notifications from the cached agenda.
export SSL_CERT_FILE="${SSL_CERT_FILE:-$PREFIX/etc/tls/cert.pem}"
vault sync --quiet >/dev/null 2>&1
vault notify >/dev/null 2>&1
