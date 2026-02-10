import { useState, useEffect, useCallback, useRef } from 'react';
import { api, type User, type Repo, type FileNode, type GitStatus } from './api';
import { Header } from './components/Header';
import { RepoSelector } from './components/RepoSelector';
import { FileTree } from './components/FileTree';
import { Editor } from './components/Editor';
import { AgentModal } from './components/AgentModal';
import { FiSave, FiFilePlus, FiCpu } from 'react-icons/fi';
import { markdownToHtml, htmlToMarkdown, extractFrontmatter, combineFrontmatter } from './utils/markdown';
import logoSvg from './assets/logo.svg';
import './App.css';

function App() {
  const [user, setUser] = useState<User | undefined>();
  const [repos, setRepos] = useState<Repo[]>([]);
  const [selectedRepo, setSelectedRepo] = useState<Repo | undefined>();
  const [repoUsers, setRepoUsers] = useState<User[]>([]);
  const [tree, setTree] = useState<FileNode[]>([]);
  const [status, setStatus] = useState<GitStatus | undefined>();
  const [selectedPath, setSelectedPath] = useState<string | undefined>();
  const [content, setContent] = useState(''); // HTML for editor
  const [originalContent, setOriginalContent] = useState(''); // HTML for comparison
  const frontmatterRef = useRef(''); // Store frontmatter separately
  const originalMarkdownRef = useRef(''); // Store original markdown for commit message generation
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [showAgentModal, setShowAgentModal] = useState(false);
  const [providers, setProviders] = useState<{ google: boolean; github: boolean; microsoft: boolean }>({ google: false, github: false, microsoft: false });

  const hasChanges = content !== originalContent;

  // Load user and providers on mount
  useEffect(() => {
    Promise.all([
      api.getMe().catch(() => undefined),
      api.getProviders().catch(() => ({ google: false, github: false, microsoft: false })),
    ]).then(([userData, providersData]) => {
      setUser(userData);
      setProviders(providersData);
      setLoading(false);
    });
  }, []);

  // Load repos when user is authenticated
  useEffect(() => {
    if (user) {
      api.listRepos().then(setRepos).catch((e) => setError(e.message));
    }
  }, [user]);

  // Load tree, status, and users when repo is selected
  useEffect(() => {
    if (selectedRepo) {
      api.getTree(selectedRepo.id).then(setTree).catch((e) => setError(e.message));
      api.getRepoStatus(selectedRepo.id).then(setStatus).catch((e) => setError(e.message));
      api.listRepoUsers(selectedRepo.id).then(setRepoUsers).catch((e) => setError(e.message));
    } else {
      setTree([]);
      setStatus(undefined);
      setRepoUsers([]);
    }
    setSelectedPath(undefined);
    setContent('');
    setOriginalContent('');
  }, [selectedRepo]);

  // Load file content when path is selected
  useEffect(() => {
    if (selectedRepo && selectedPath) {
      api.getFile(selectedRepo.id, selectedPath)
        .then((file) => {
          // Extract frontmatter and convert markdown to HTML
          const { frontmatter, content: markdownContent } = extractFrontmatter(file.content);
          frontmatterRef.current = frontmatter;
          originalMarkdownRef.current = markdownContent; // Store original for commit message
          const html = markdownToHtml(markdownContent);
          setContent(html);
          setOriginalContent(html);
        })
        .catch((e) => setError(e.message));
    }
  }, [selectedRepo, selectedPath]);

  const handleSave = useCallback(async () => {
    if (!selectedRepo || !selectedPath || !hasChanges) return;

    setSaving(true);
    setError('');
    try {
      // Convert HTML back to markdown and add frontmatter
      const markdown = htmlToMarkdown(content);
      const fullContent = combineFrontmatter(frontmatterRef.current, markdown);

      // Generate commit message using AI
      let message: string;
      try {
        message = await api.generateCommitMessage(
          selectedPath,
          originalMarkdownRef.current,
          markdown
        );
      } catch {
        // Fallback if AI fails
        message = `Updated ${selectedPath}`;
      }

      await api.saveFile(selectedRepo.id, selectedPath, fullContent, message);
      setOriginalContent(content);
      originalMarkdownRef.current = markdown; // Update original for next save
      // Refresh status
      const newStatus = await api.getRepoStatus(selectedRepo.id);
      setStatus(newStatus);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save');
    } finally {
      setSaving(false);
    }
  }, [selectedRepo, selectedPath, content, hasChanges]);

  const handleCreateFile = async (directory: string) => {
    if (!selectedRepo) return;

    const filename = prompt('File name:', 'new-file.md');
    if (!filename) return;

    const path = directory ? `${directory}/${filename}` : filename;
    const defaultContent = `# ${filename.replace('.md', '')}\n\n`;

    try {
      await api.createFile(selectedRepo.id, path, defaultContent, `Create ${path}`);
      // Refresh tree
      const newTree = await api.getTree(selectedRepo.id);
      setTree(newTree);
      setSelectedPath(path);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create file');
    }
  };

  const handleDeleteFile = async (path: string) => {
    if (!selectedRepo) return;

    try {
      await api.deleteFile(selectedRepo.id, path, `Delete ${path}`);
      // Refresh tree
      const newTree = await api.getTree(selectedRepo.id);
      setTree(newTree);
      if (selectedPath === path) {
        setSelectedPath(undefined);
        setContent('');
        setOriginalContent('');
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete file');
    }
  };

  const handleAddRepo = async (name: string, url: string, token: string) => {
    try {
      const repo = await api.createRepo(name, url, token);
      setRepos([...repos, repo]);
      setSelectedRepo(repo);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to add repository');
    }
  };

  const handleDeleteRepo = async (id: string) => {
    try {
      await api.deleteRepo(id);
      setRepos(repos.filter((r) => r.id !== id));
      if (selectedRepo?.id === id) {
        setSelectedRepo(undefined);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete repository');
    }
  };

  const handlePull = async (id: string) => {
    try {
      await api.pullRepo(id);
      // Refresh tree and status
      const newTree = await api.getTree(id);
      const newStatus = await api.getRepoStatus(id);
      setTree(newTree);
      setStatus(newStatus);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to pull changes');
    }
  };

  const handlePush = async (id: string) => {
    await api.pushRepo(id);
    const newStatus = await api.getRepoStatus(id);
    setStatus(newStatus);
  };

  const handleShare = async (email: string) => {
    if (!selectedRepo) return;
    await api.shareRepo(selectedRepo.id, email);
    // Refresh user list
    const users = await api.listRepoUsers(selectedRepo.id);
    setRepoUsers(users);
  };

  const handleUnshare = async (userId: string) => {
    if (!selectedRepo) return;
    await api.unshareRepo(selectedRepo.id, userId);
    // Refresh user list
    const users = await api.listRepoUsers(selectedRepo.id);
    setRepoUsers(users);
  };

  const handleAgentRefresh = async () => {
    if (!selectedRepo) return;
    // Refresh tree and status when new documents are created
    const newTree = await api.getTree(selectedRepo.id);
    const newStatus = await api.getRepoStatus(selectedRepo.id);
    setTree(newTree);
    setStatus(newStatus);
  };

  const handleAgentComplete = async (path: string) => {
    if (!selectedRepo) return;
    // Select the file and close modal
    setSelectedPath(path);
    setShowAgentModal(false);
  };

  if (loading) {
    return <div className="loading">Loading...</div>;
  }

  if (!user) {
    return (
      <div className="login-page">
        <div className="login-card">
          <img src={logoSvg} alt="Geal AI" style={{ width: 64, height: 64, marginBottom: 16 }} />
          <h1><span style={{ color: '#f5b041' }}>Geal</span> Knowledge</h1>
          <p>AI-powered knowledge base editor with git-backed storage.</p>
          <div style={{ display: 'flex', flexDirection: 'column', gap: '12px', marginTop: '24px' }}>
            {providers.google && (
              <a href="/auth/google" className="btn btn-primary btn-lg">
                Sign in with Google
              </a>
            )}
            {providers.github && (
              <a href="/auth/github" className="btn btn-primary btn-lg" style={{ backgroundColor: '#24292e' }}>
                Sign in with GitHub
              </a>
            )}
            {providers.microsoft && (
              <a href="/auth/microsoft" className="btn btn-primary btn-lg" style={{ backgroundColor: '#00a4ef' }}>
                Sign in with Microsoft
              </a>
            )}
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="app">
      <Header user={user} />

      <div className="main">
        <aside className="sidebar">
          <RepoSelector
            repos={repos}
            selectedRepo={selectedRepo}
            status={status}
            currentUser={user}
            repoUsers={repoUsers}
            onSelect={setSelectedRepo}
            onAdd={handleAddRepo}
            onDelete={handleDeleteRepo}
            onPull={handlePull}
            onPush={handlePush}
            onShare={handleShare}
            onUnshare={handleUnshare}
          />

          {selectedRepo && (
            <>
              <div className="sidebar-header">
                <span>Files</span>
                <div className="sidebar-actions">
                  <button
                    className="btn btn-icon"
                    onClick={() => setShowAgentModal(true)}
                    title="AI Import"
                  >
                    <FiCpu />
                  </button>
                  <button
                    className="btn btn-icon"
                    onClick={() => handleCreateFile('')}
                    title="New file in root"
                  >
                    <FiFilePlus />
                  </button>
                </div>
              </div>
              <FileTree
                nodes={tree}
                selectedPath={selectedPath}
                onSelect={setSelectedPath}
                onDelete={handleDeleteFile}
                onCreateFile={handleCreateFile}
              />
            </>
          )}
        </aside>

        <main className="content">
          {selectedPath ? (
            <>
              <div className="editor-header">
                <span className="file-path">{selectedPath}</span>
                {hasChanges && <span className="badge warning">unsaved</span>}
                <button
                  className="btn btn-primary"
                  onClick={handleSave}
                  disabled={!hasChanges || saving}
                >
                  <FiSave /> {saving ? 'Saving...' : 'Save'}
                </button>
              </div>
              {error && <div className="error">{error}</div>}
              <Editor content={content} onChange={setContent} onSave={handleSave} />
            </>
          ) : (
            <div className="empty-state">
              {selectedRepo ? (
                <p>Select a markdown file from the tree to start editing.</p>
              ) : (
                <p>Select or add a repository to get started.</p>
              )}
            </div>
          )}
        </main>
      </div>

      {showAgentModal && selectedRepo && (
        <AgentModal
          repoId={selectedRepo.id}
          onClose={() => setShowAgentModal(false)}
          onComplete={handleAgentComplete}
          onRefresh={handleAgentRefresh}
        />
      )}
    </div>
  );
}

export default App;
