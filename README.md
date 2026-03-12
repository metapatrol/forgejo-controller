# platform-operator

Kubernetes operator for managing platform-level resources as CRDs.

Manages the full lifecycle of platform projects: code hosting (Forgejo), CI (Woodpecker),
team access, secrets, and more — all declaratively via Kubernetes custom resources.

## CRDs

- `PlatformProject` — coming soon

## Components

- **platformd** — operator daemon (controller-manager)
- **platformctl** — CLI client

## Status

🚧 Early development
