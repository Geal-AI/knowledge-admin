# CLAUDE.md

<!-- Inherits from: ../CLAUDE.md (geal-ai org config) -->

## Project Identity

**Name:** knowledge-admin
**Type:** Web Application (Full Stack)
**Language:** Go 1.25+ (backend), React + TypeScript (frontend)
**Purpose:** Multi-user knowledge base editor with git-backed storage

**What it does:**
Curate markdown knowledge bases stored in GitHub repos. Users authenticate via OAuth (Google, GitHub, or Microsoft), clone repos with personal access tokens, edit files through a WYSIWYG markdown editor, and sync changes.

## Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                         Frontend (React)                         │
│  • Multi-OAuth login (Google, GitHub, Microsoft)                │
│  • Repo selector + git status                                    │
│  • File tree navigation                                          │
│  • TipTap WYSIWYG markdown editor                               │
└──────────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌──────────────────────────────────────────────────────────────────┐
│                      Backend (Go + Chi)                           │
│  • /auth/* - Multi-provider OAuth (Google, GitHub, Microsoft)   │
│  • /api/repos/* - Clone, pull, push, status                      │
│  • /api/repos/:id/files/* - CRUD for markdown files              │
│  • /api/repos/:id/tree - File tree listing                       │
└──────────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌──────────────────────────────────────────────────────────────────┐
│                         SQLite                                    │
│  • users (OAuth profiles - Google/GitHub/Microsoft)              │
│  • sessions (auth sessions)                                      │
│  • repos (cloned repos metadata)                                 │
│  • repo_access (shared access)                                   │
└──────────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌──────────────────────────────────────────────────────────────────┐
│                    Local Filesystem                               │
│  ~/.knowledge-admin/repos/{repo-id}/  (cloned repos)             │
└──────────────────────────────────────────────────────────────────┘
```

## Build & Test

```bash
# Install dependencies
go mod download
cd web && npm install

# Build frontend
cd web && npm run build

# Build backend
go build -o bin/server ./cmd/server

# Run (requires Google OAuth credentials)
./bin/server

# Or use Makefile
make deps
make all    # builds frontend + backend
make run    # builds and runs

# Development (hot reload)
# Terminal 1: Backend
make dev    # requires 'air' installed

# Terminal 2: Frontend
make frontend-dev

# Tests
make test
make test-coverage
```

## Environment Variables

**OAuth Providers** (at least one required):
```bash
# Google OAuth
GOOGLE_CLIENT_ID=xxx.apps.googleusercontent.com
GOOGLE_CLIENT_SECRET=xxx
GOOGLE_REDIRECT_URL=http://localhost:8080/auth/google/callback

# GitHub OAuth
GITHUB_CLIENT_ID=xxx
GITHUB_CLIENT_SECRET=xxx
GITHUB_REDIRECT_URL=http://localhost:8080/auth/github/callback

# Microsoft OAuth
MICROSOFT_CLIENT_ID=xxx
MICROSOFT_CLIENT_SECRET=xxx
MICROSOFT_REDIRECT_URL=http://localhost:8080/auth/microsoft/callback
```

Optional:
```bash
PORT=8080
DATA_DIR=~/.knowledge-admin
DATABASE_PATH=~/.knowledge-admin/knowledge-admin.db
REPOS_DIR=~/.knowledge-admin/repos
SESSION_SECRET=change-me-in-production
ANTHROPIC_API_KEY=  # For future ingestion feature
```

## Package Organization

**`cmd/server/`** - Main entry point
**`internal/`** - Private packages:
  - `database/` - SQLite schema, queries
  - `handlers/` - HTTP handlers (auth, repos, files)
  - `middleware/` - Auth middleware
**`pkg/`** - Public packages:
  - `config/` - Environment configuration
  - `gitops/` - Git clone/pull/push operations
**`web/`** - React frontend (Vite + TypeScript)

## API Endpoints

```
Auth (no auth required):
  GET  /auth/providers         - Get configured OAuth providers
  GET  /auth/google            - Initiate Google OAuth
  GET  /auth/google/callback   - Google OAuth callback
  GET  /auth/github            - Initiate GitHub OAuth
  GET  /auth/github/callback   - GitHub OAuth callback
  GET  /auth/microsoft         - Initiate Microsoft OAuth
  GET  /auth/microsoft/callback - Microsoft OAuth callback
  POST /auth/logout            - Clear session

API (auth required):
  GET    /api/me                     - Current user
  GET    /api/repos                  - List repos
  POST   /api/repos                  - Clone new repo
  DELETE /api/repos/:id              - Delete repo
  POST   /api/repos/:id/pull         - Git pull
  POST   /api/repos/:id/push         - Git push
  GET    /api/repos/:id/status       - Git status
  GET    /api/repos/:id/tree         - File tree
  GET    /api/repos/:id/files/*path  - Read file
  PUT    /api/repos/:id/files/*path  - Write file
  POST   /api/repos/:id/files        - Create file
  DELETE /api/repos/:id/files/*path  - Delete file
```

## Critical Rules

**Git Operations:**
- No merge conflict resolution - fail and show error
- No branches/PRs (yet) - direct to default branch
- Tokens stored per-repo, user re-enters if lost

**Security:**
- Path traversal protection on all file operations
- Session cookies HttpOnly, SameSite=Lax
- GitHub tokens stored in SQLite (not encrypted yet)

**Data Model:**
- Users can have multiple repos
- Repos can be shared between users (via repo_access)
- Only owner can delete repo

## Future Features (Not Implemented)

- [ ] PDF/URL ingestion via Claude API
- [ ] Branches and PR workflow
- [ ] Merge conflict resolution
- [ ] Token encryption at rest
- [ ] Real-time collaboration
- [ ] Search across repos

## References

- **Org Config:** `../CLAUDE.md`
- **Previous Project:** `../geal-knowledge-admin/` (pipeline approach)
- **TipTap Docs:** https://tiptap.dev/docs

---

**Last Updated:** 2026-02-08
**Maintained By:** Matthew White (@mwhite42)
