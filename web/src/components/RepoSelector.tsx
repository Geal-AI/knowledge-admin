import { useState } from 'react';
import { FiPlus, FiTrash2, FiRefreshCw, FiUpload, FiUsers, FiX } from 'react-icons/fi';
import type { Repo, GitStatus, User } from '../api';

interface RepoSelectorProps {
  repos: Repo[];
  selectedRepo?: Repo;
  status?: GitStatus;
  currentUser?: User;
  repoUsers: User[];
  onSelect: (repo: Repo) => void;
  onAdd: (name: string, url: string, token: string) => Promise<void>;
  onDelete: (id: string) => Promise<void>;
  onPull: (id: string) => Promise<void>;
  onPush: (id: string) => Promise<void>;
  onShare: (email: string) => Promise<void>;
  onUnshare: (userId: string) => Promise<void>;
}

export function RepoSelector({
  repos,
  selectedRepo,
  status,
  currentUser,
  repoUsers,
  onSelect,
  onAdd,
  onDelete,
  onPull,
  onPush,
  onShare,
  onUnshare,
}: RepoSelectorProps) {
  const [showAddForm, setShowAddForm] = useState(false);
  const [showShareModal, setShowShareModal] = useState(false);
  const [name, setName] = useState('');
  const [url, setUrl] = useState('');
  const [token, setToken] = useState('');
  const [shareEmail, setShareEmail] = useState('');
  const [loading, setLoading] = useState(false);
  const [shareLoading, setShareLoading] = useState(false);
  const [error, setError] = useState('');
  const [shareError, setShareError] = useState('');

  const isOwner = selectedRepo && currentUser && selectedRepo.owner_id === currentUser.id;

  const handleAdd = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    setError('');
    try {
      await onAdd(name, url, token);
      setShowAddForm(false);
      setName('');
      setUrl('');
      setToken('');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to add repository');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="repo-selector">
      <div className="repo-header">
        <select
          value={selectedRepo?.id || ''}
          onChange={(e) => {
            const repo = repos.find((r) => r.id === e.target.value);
            if (repo) onSelect(repo);
          }}
          className="repo-select"
        >
          <option value="">Select a repository...</option>
          {repos.map((repo) => (
            <option key={repo.id} value={repo.id}>
              {repo.name}
            </option>
          ))}
        </select>
        <button className="btn btn-icon" onClick={() => setShowAddForm(true)} title="Add repository">
          <FiPlus />
        </button>
      </div>

      {selectedRepo && (
        <div className="repo-actions">
          {status && (
            <div className="git-status">
              {!status.clean && <span className="badge warning">unsaved</span>}
              {status.ahead > 0 && (
                <span className="badge info" title="Changes ready to publish">
                  {status.ahead} to publish
                </span>
              )}
              {status.behind > 0 && (
                <span className="badge warning" title="Updates available from server">
                  {status.behind} update{status.behind > 1 ? 's' : ''} available
                </span>
              )}
            </div>
          )}
          <div className="action-buttons">
            <button
              className="btn btn-sm"
              onClick={() => onPull(selectedRepo.id)}
              title="Get latest changes from server"
            >
              <FiRefreshCw /> Refresh
            </button>
            <button
              className="btn btn-sm btn-primary"
              onClick={() => onPush(selectedRepo.id)}
              title="Publish your changes to server"
              disabled={!status?.ahead}
            >
              <FiUpload /> Publish
            </button>
            <button
              className="btn btn-sm"
              onClick={() => {
                setShareError('');
                setShowShareModal(true);
              }}
              title="Share repository"
            >
              <FiUsers />
            </button>
            {isOwner && (
              <button
                className="btn btn-sm btn-danger"
                onClick={() => {
                  if (confirm(`Delete repository "${selectedRepo.name}"?`)) {
                    onDelete(selectedRepo.id);
                  }
                }}
                title="Delete repository"
              >
                <FiTrash2 />
              </button>
            )}
          </div>
        </div>
      )}

      {showAddForm && (
        <div className="modal-overlay" onClick={() => setShowAddForm(false)}>
          <div className="modal" onClick={(e) => e.stopPropagation()}>
            <h3>Add Repository</h3>
            <form onSubmit={handleAdd}>
              <div className="form-group">
                <label>Name</label>
                <input
                  type="text"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="My Knowledge Base"
                  required
                />
              </div>
              <div className="form-group">
                <label>GitHub URL</label>
                <input
                  type="text"
                  value={url}
                  onChange={(e) => setUrl(e.target.value)}
                  placeholder="https://github.com/user/repo"
                  required
                />
              </div>
              <div className="form-group">
                <label>GitHub Token (PAT)</label>
                <input
                  type="password"
                  value={token}
                  onChange={(e) => setToken(e.target.value)}
                  placeholder="ghp_..."
                  required
                />
                <small>
                  Create a{' '}
                  <a href="https://github.com/settings/tokens" target="_blank" rel="noopener">
                    Personal Access Token
                  </a>{' '}
                  with repo permissions
                </small>
              </div>
              {error && <div className="error">{error}</div>}
              <div className="form-actions">
                <button type="button" className="btn" onClick={() => setShowAddForm(false)}>
                  Cancel
                </button>
                <button type="submit" className="btn btn-primary" disabled={loading}>
                  {loading ? 'Cloning...' : 'Add Repository'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {showShareModal && selectedRepo && (
        <div className="modal-overlay" onClick={() => setShowShareModal(false)}>
          <div className="modal" onClick={(e) => e.stopPropagation()}>
            <h3>Share Repository</h3>
            <p className="modal-subtitle">Manage who has access to "{selectedRepo.name}"</p>

            <div className="user-list">
              {repoUsers.map((u) => (
                <div key={u.id} className="user-item">
                  <div className="user-info">
                    {u.picture_url && (
                      <img src={u.picture_url} alt="" className="user-avatar" />
                    )}
                    <div>
                      <div className="user-name">{u.name}</div>
                      <div className="user-email">{u.email}</div>
                    </div>
                  </div>
                  {u.id === selectedRepo.owner_id ? (
                    <span className="badge">Owner</span>
                  ) : isOwner ? (
                    <button
                      className="btn btn-sm btn-icon"
                      onClick={async () => {
                        if (confirm(`Remove ${u.name}'s access?`)) {
                          try {
                            await onUnshare(u.id);
                          } catch (err) {
                            setShareError(err instanceof Error ? err.message : 'Failed to remove access');
                          }
                        }
                      }}
                      title="Remove access"
                    >
                      <FiX />
                    </button>
                  ) : null}
                </div>
              ))}
            </div>

            {isOwner && (
              <form
                className="share-form"
                onSubmit={async (e) => {
                  e.preventDefault();
                  setShareLoading(true);
                  setShareError('');
                  try {
                    await onShare(shareEmail);
                    setShareEmail('');
                  } catch (err) {
                    setShareError(err instanceof Error ? err.message : 'Failed to share');
                  } finally {
                    setShareLoading(false);
                  }
                }}
              >
                <input
                  type="email"
                  value={shareEmail}
                  onChange={(e) => setShareEmail(e.target.value)}
                  placeholder="Enter email address..."
                  required
                />
                <button type="submit" className="btn btn-primary" disabled={shareLoading}>
                  {shareLoading ? 'Adding...' : 'Add'}
                </button>
              </form>
            )}

            {shareError && <div className="error">{shareError}</div>}

            <div className="form-actions">
              <button className="btn" onClick={() => setShowShareModal(false)}>
                Done
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
