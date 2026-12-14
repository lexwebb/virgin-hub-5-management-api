# Virgin Hub 5 Management API

An unofficial, local-network management API for the Virgin Media Hub 5 (Sagemcom F3896LG). This repository is the starting point for documenting and building tooling around the Hub 5 admin API.

## Current status

The [`openapi/openapi.json`](openapi/openapi.json) spec was extracted from the Hub 5 admin UI JavaScript bundle. It lists 82 paths and 119 operations. Request bodies and selected responses are inferred from how the UI constructs requests and reads responses; they have not all been verified against authenticated API traffic.

The initial bundle came from firmware `LG-RDK_13.7.3-2509.5`. The API is undocumented, firmware-specific, and may change. No write requests were sent while preparing this spec.

## API basics

- Default local base URL: `https://192.168.0.1/rest/v1`
- Authentication: bearer token from `POST /user/login`
- The Hub allows one admin session at a time. Close or log out of the admin UI before using another authenticated client.
- The Hub uses a self-signed certificate. Clients should handle trust explicitly and avoid sending credentials over an untrusted network.

Use this only with a Hub you own or are authorized to manage. Do not commit passwords, session tokens, device serials, or MAC addresses.

## Planned direction

The first milestone is a reliable, documented client for read and configuration operations, with clear handling for firmware differences, session conflicts, and settings that can interrupt connectivity.
