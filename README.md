# Knowledge Admin

A web-based knowledge base editor with git-backed storage. Manage your markdown documentation repositories with a clean WYSIWYG editor.

## Features

- **Google OAuth** - Secure authentication
- **Multi-repo support** - Manage multiple knowledge bases
- **File tree navigation** - Browse repository structure
- **WYSIWYG editor** - TipTap-based markdown editing with:
  - Headings, bold, italic, code
  - Lists, blockquotes, code blocks
  - Tables, links, images
  - Keyboard shortcuts (Ctrl+S to save)
- **Git sync** - Pull and push changes to GitHub

## Quick Start

### Prerequisites

- Go 1.25+
- Node.js 20+
- Git
- Google OAuth credentials

### Setup Google OAuth

1. Go to [Google Cloud Console](https://console.cloud.google.com/)
2. Create a new project or select existing
3. Enable "Google+ API" or "Google Identity"
4. Create OAuth 2.0 credentials (Web application)
5. Add `http://localhost:8080/auth/google/callback` to authorized redirect URIs

### Install & Run

```bash
# Clone
git clone https://github.com/geal-ai/knowledge-admin.git
cd knowledge-admin

# Install dependencies
go mod download
cd web && npm install && cd ..

# Create .env from template
cp .env.example .env
# Edit .env with your Google OAuth credentials

# Build and run
make all
make run
```

Open http://localhost:8080 in your browser.

### Development

```bash
# Terminal 1: Backend with hot reload (requires air)
make dev

# Terminal 2: Frontend dev server
make frontend-dev
```

## Usage

1. **Sign in** with Google
2. **Add a repository** - Enter name, GitHub URL, and a [Personal Access Token](https://github.com/settings/tokens) with `repo` scope
3. **Browse files** - Click markdown files in the tree to edit
4. **Edit** - Use the toolbar or keyboard shortcuts
5. **Save** - Ctrl+S or click Save (commits locally)
6. **Push** - Click Push to sync to GitHub

## Configuration

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | 8080 | Server port |
| `DATA_DIR` | ~/.knowledge-admin | Data directory |
| `GOOGLE_CLIENT_ID` | (required) | Google OAuth client ID |
| `GOOGLE_CLIENT_SECRET` | (required) | Google OAuth client secret |
| `SESSION_SECRET` | change-me | Session encryption key |

See `.env.example` for all options.

## License

Proprietary - The White Group LLC
