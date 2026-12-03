#!/bin/sh
set -e
cd "$(dirname "$0")"
docker network create --internal s2-inner >/dev/null 2>&1 || true
docker network create s2-outer >/dev/null 2>&1 || true
for m in key cert pass; do docker build -q --build-arg MODE=$m -t s2-$m . >/dev/null; done
docker rm -f s2-b1 s2-b2 s2-target >/dev/null 2>&1 || true
docker run -d --name s2-b1 --network s2-outer -p 127.0.0.1:2201:22 s2-key >/dev/null
docker network connect s2-inner s2-b1
docker run -d --cap-add NET_ADMIN --name s2-b2 --network s2-inner s2-cert >/dev/null
docker run -d --name s2-target --network s2-inner s2-pass >/dev/null
docker ps --format '{{.Names}} {{.Ports}}'
