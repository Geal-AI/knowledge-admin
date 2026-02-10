const API_BASE = '/api';

export interface User {
  id: string;
  email: string;
  name: string;
  picture_url?: string;
}

export interface Repo {
  id: string;
  name: string;
  github_url: string;
  local_path: string;
  owner_id: string;
  last_synced_at?: string;
  created_at: string;
}

export interface FileNode {
  name: string;
  path: string;
  type: 'file' | 'directory';
  children?: FileNode[];
}

export interface GitStatus {
  branch: string;
  clean: boolean;
  ahead: number;
  behind: number;
  modified?: string[];
  untracked?: string[];
  staged?: string[];
}

class ApiClient {
  private async fetch<T>(path: string, options?: RequestInit): Promise<T> {
    const response = await fetch(`${API_BASE}${path}`, {
      ...options,
      credentials: 'include',
      headers: {
        'Content-Type': 'application/json',
        ...options?.headers,
      },
    });

    if (response.status === 401) {
      // Don't auto-redirect - let the App component show the login UI
      throw new Error('Unauthorized');
    }

    if (!response.ok) {
      const text = await response.text();
      throw new Error(text || response.statusText);
    }

    if (response.status === 204) {
      return {} as T;
    }

    return response.json();
  }

  // Auth
  async getMe(): Promise<User> {
    return this.fetch('/me');
  }

  async getProviders(): Promise<{ google: boolean; github: boolean; microsoft: boolean }> {
    const response = await fetch('/auth/providers', {
      credentials: 'include',
    });
    return response.json();
  }

  // Repos
  async listRepos(): Promise<Repo[]> {
    return this.fetch('/repos');
  }

  async createRepo(name: string, githubUrl: string, githubToken: string): Promise<Repo> {
    return this.fetch('/repos', {
      method: 'POST',
      body: JSON.stringify({ name, github_url: githubUrl, github_token: githubToken }),
    });
  }

  async deleteRepo(id: string): Promise<void> {
    return this.fetch(`/repos/${id}`, { method: 'DELETE' });
  }

  async pullRepo(id: string): Promise<void> {
    return this.fetch(`/repos/${id}/pull`, { method: 'POST' });
  }

  async pushRepo(id: string): Promise<void> {
    return this.fetch(`/repos/${id}/push`, { method: 'POST' });
  }

  async getRepoStatus(id: string): Promise<GitStatus> {
    return this.fetch(`/repos/${id}/status`);
  }

  // Sharing
  async listRepoUsers(repoId: string): Promise<User[]> {
    return this.fetch(`/repos/${repoId}/users`);
  }

  async shareRepo(repoId: string, email: string): Promise<void> {
    return this.fetch(`/repos/${repoId}/share`, {
      method: 'POST',
      body: JSON.stringify({ email }),
    });
  }

  async unshareRepo(repoId: string, userId: string): Promise<void> {
    return this.fetch(`/repos/${repoId}/users/${userId}`, { method: 'DELETE' });
  }

  // Files
  async getTree(repoId: string): Promise<FileNode[]> {
    return this.fetch(`/repos/${repoId}/tree`);
  }

  async getFile(repoId: string, path: string): Promise<{ path: string; content: string }> {
    return this.fetch(`/repos/${repoId}/files/${path}`);
  }

  async saveFile(repoId: string, path: string, content: string, commitMessage?: string): Promise<void> {
    return this.fetch(`/repos/${repoId}/files/${path}`, {
      method: 'PUT',
      body: JSON.stringify({ content, commit_message: commitMessage }),
    });
  }

  async createFile(repoId: string, path: string, content: string, commitMessage?: string): Promise<void> {
    return this.fetch(`/repos/${repoId}/files`, {
      method: 'POST',
      body: JSON.stringify({ path, content, commit_message: commitMessage }),
    });
  }

  async deleteFile(repoId: string, path: string, commitMessage?: string): Promise<void> {
    const query = commitMessage ? `?commit_message=${encodeURIComponent(commitMessage)}` : '';
    return this.fetch(`/repos/${repoId}/files/${path}${query}`, { method: 'DELETE' });
  }

  // AI
  async generateCommitMessage(
    path: string,
    originalContent: string,
    newContent: string
  ): Promise<string> {
    const result = await this.fetch<{ message: string }>('/generate-commit-message', {
      method: 'POST',
      body: JSON.stringify({
        path,
        original_content: originalContent,
        new_content: newContent,
      }),
    });
    return result.message;
  }

  // Agent processing
  async processFile(repoId: string, file: File): Promise<AgentProcessResult> {
    const formData = new FormData();
    formData.append('file', file);

    const response = await fetch(`${API_BASE}/repos/${repoId}/agent/process-file`, {
      method: 'POST',
      credentials: 'include',
      body: formData,
    });

    if (response.status === 401) {
      // Don't auto-redirect - let the App component show the login UI
      throw new Error('Unauthorized');
    }

    if (!response.ok) {
      const text = await response.text();
      throw new Error(text || response.statusText);
    }

    return response.json();
  }

  async processUrl(repoId: string, url: string): Promise<AgentProcessResult> {
    return this.fetch(`/repos/${repoId}/agent/process-url`, {
      method: 'POST',
      body: JSON.stringify({ url }),
    });
  }

  async processResearch(repoId: string, query: string): Promise<AgentProcessResult | TaskStartResult> {
    const response = await fetch(`${API_BASE}/repos/${repoId}/agent/process-research`, {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ query, async: true }),
    });

    if (response.status === 401) {
      // Don't auto-redirect - let the App component show the login UI
      throw new Error('Unauthorized');
    }

    if (!response.ok) {
      const text = await response.text();
      throw new Error(text || response.statusText);
    }

    return response.json();
  }

  async getTask(taskId: string): Promise<TaskStatus> {
    return this.fetch(`/tasks/${taskId}`);
  }

  // Stream task updates via Server-Sent Events
  streamTask(
    taskId: string,
    onProgress: (status: TaskStatus) => void,
    onComplete: (status: TaskStatus) => void,
    onError: (error: Error) => void
  ): () => void {
    const eventSource = new EventSource(`${API_BASE}/tasks/${taskId}/stream`, {
      withCredentials: true,
    });

    let completed = false;

    eventSource.onmessage = (event) => {
      try {
        const update = JSON.parse(event.data) as TaskStatus;

        // Map the update to full TaskStatus format
        const status: TaskStatus = {
          id: update.id || taskId,
          type: update.type || 'research',
          status: update.status,
          progress: update.progress,
          result: update.result,
          error: update.error,
          created_at: update.created_at || new Date().toISOString(),
          updated_at: update.updated_at || new Date().toISOString(),
        };

        if (status.status === 'completed' || status.status === 'failed') {
          completed = true;
          eventSource.close();
          onComplete(status);
        } else {
          onProgress(status);
        }
      } catch (err) {
        console.error('Failed to parse SSE message:', err);
      }
    };

    eventSource.onerror = () => {
      eventSource.close();
      // Only report error if we haven't completed successfully
      // SSE connection closing after completion is normal
      if (!completed) {
        // If we have a last status, try to fetch the final status
        this.getTask(taskId)
          .then((status) => {
            if (status.status === 'completed' || status.status === 'failed') {
              onComplete(status);
            } else {
              onError(new Error('Connection to research service lost. Please check the task status.'));
            }
          })
          .catch(() => {
            onError(new Error('Connection to research service lost'));
          });
      }
    };

    // Return cleanup function
    return () => {
      completed = true; // Prevent error callback on manual close
      eventSource.close();
    };
  }

  // Poll for task completion (fallback if SSE not supported)
  async waitForTask(
    taskId: string,
    onProgress?: (status: TaskStatus) => void,
    pollInterval = 2000,
    maxWait = 600000
  ): Promise<TaskStatus> {
    const startTime = Date.now();

    while (Date.now() - startTime < maxWait) {
      const status = await this.getTask(taskId);

      if (onProgress) {
        onProgress(status);
      }

      if (status.status === 'completed' || status.status === 'failed') {
        return status;
      }

      await new Promise(resolve => setTimeout(resolve, pollInterval));
    }

    throw new Error('Task timed out');
  }
}

export interface DocumentInfo {
  path: string;
  title: string;
}

export interface AgentProcessResult {
  documents: DocumentInfo[];
  index_updates: number;
  summary: string;
}

export interface TaskStartResult {
  task_id: string;
  message: string;
}

export interface TaskStatus {
  id: string;
  type: string;
  status: 'pending' | 'running' | 'completed' | 'failed';
  progress?: string;
  result?: AgentProcessResult;
  error?: string;
  created_at: string;
  updated_at: string;
}

export function isTaskStartResult(result: AgentProcessResult | TaskStartResult): result is TaskStartResult {
  return 'task_id' in result;
}

export const api = new ApiClient();
