import { useState, useRef, useCallback } from 'react';
import { FiFile, FiLink, FiSearch, FiUpload, FiX, FiCheck } from 'react-icons/fi';
import { api, type AgentProcessResult, isTaskStartResult } from '../api';

type TabType = 'file' | 'url' | 'research';
type ProcessingStatus = 'idle' | 'processing' | 'success' | 'error';

interface AgentModalProps {
  repoId: string;
  onClose: () => void;
  onComplete: (path: string) => void;
  onRefresh: () => void; // Called when documents are created to refresh the tree
}

export function AgentModal({ repoId, onClose, onComplete, onRefresh }: AgentModalProps) {
  const [activeTab, setActiveTab] = useState<TabType>('file');
  const [status, setStatus] = useState<ProcessingStatus>('idle');
  const [error, setError] = useState('');
  const [result, setResult] = useState<AgentProcessResult | null>(null);
  const [progress, setProgress] = useState('');

  // File tab state
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [isDragging, setIsDragging] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);

  // URL tab state
  const [url, setUrl] = useState('');

  // Research tab state
  const [query, setQuery] = useState('');

  const handleDragOver = useCallback((e: React.DragEvent) => {
    e.preventDefault();
    setIsDragging(true);
  }, []);

  const handleDragLeave = useCallback((e: React.DragEvent) => {
    e.preventDefault();
    setIsDragging(false);
  }, []);

  const handleDrop = useCallback((e: React.DragEvent) => {
    e.preventDefault();
    setIsDragging(false);
    const file = e.dataTransfer.files[0];
    if (file) {
      setSelectedFile(file);
    }
  }, []);

  const handleFileSelect = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (file) {
      setSelectedFile(file);
    }
  };

  const handleProcess = async () => {
    setStatus('processing');
    setError('');
    setResult(null);
    setProgress('Starting...');

    try {
      let processResult: AgentProcessResult;

      switch (activeTab) {
        case 'file':
          if (!selectedFile) throw new Error('Please select a file');
          setProgress('Processing file...');
          processResult = await api.processFile(repoId, selectedFile);
          break;
        case 'url':
          if (!url.trim()) throw new Error('Please enter a URL');
          setProgress('Fetching and processing URL...');
          processResult = await api.processUrl(repoId, url.trim());
          break;
        case 'research': {
          if (!query.trim()) throw new Error('Please enter a research query');
          setProgress('Starting research...');

          const response = await api.processResearch(repoId, query.trim());

          // Check if this is an async task
          if (isTaskStartResult(response)) {
            setProgress('Researching... (this may take several minutes)');

            // Use polling for reliability (research can take 5+ minutes)
            const finalStatus = await api.waitForTask(
              response.task_id,
              (taskStatus) => {
                if (taskStatus.progress) {
                  setProgress(taskStatus.progress);
                }
              },
              3000,  // Poll every 3 seconds
              600000 // 10 minute timeout
            );

            if (finalStatus.status === 'failed') {
              throw new Error(finalStatus.error || 'Research failed');
            }
            if (!finalStatus.result) {
              throw new Error('No result from research task');
            }
            processResult = finalStatus.result;
          } else {
            // Synchronous result
            processResult = response;
          }
          break;
        }
      }

      setResult(processResult);
      setStatus('success');

      // Refresh the file tree immediately when documents are created
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Processing failed');
      setStatus('error');
    }
  };

  const handleDone = () => {
    if (result && result.documents.length > 0) {
      onComplete(result.documents[0].path);
    }
    onClose();
  };

  const canProcess = () => {
    switch (activeTab) {
      case 'file':
        return selectedFile !== null;
      case 'url':
        return url.trim().length > 0;
      case 'research':
        return query.trim().length > 0;
    }
  };

  return (
    <div className="modal-overlay" onClick={onClose}>
      <div className="modal agent-modal" onClick={(e) => e.stopPropagation()}>
        <div className="modal-header">
          <h3>AI Content Import</h3>
          <button className="btn btn-icon" onClick={onClose}>
            <FiX />
          </button>
        </div>

        {status === 'success' && result ? (
          <div className="agent-success">
            <div className="success-icon">
              <FiCheck />
            </div>
            <h4>Content Added</h4>
            {result.summary && (
              <p className="success-summary">{result.summary}</p>
            )}
            <div className="created-documents">
              <p><strong>Created {result.documents.length} document{result.documents.length !== 1 ? 's' : ''}:</strong></p>
              <ul>
                {result.documents.map((doc, index) => (
                  <li key={index}>
                    <code>{doc.path}</code>
                    <span className="doc-title"> - {doc.title}</span>
                  </li>
                ))}
              </ul>
            </div>
            {result.index_updates > 0 && (
              <p className="index-updates">
                Updated {result.index_updates} index file{result.index_updates !== 1 ? 's' : ''}
              </p>
            )}
            <div className="form-actions">
              <button className="btn btn-primary" onClick={handleDone}>
                {result.documents.length === 1 ? 'View File' : 'View First File'}
              </button>
            </div>
          </div>
        ) : (
          <>
            <div className="agent-tabs">
              <button
                className={`agent-tab ${activeTab === 'file' ? 'active' : ''}`}
                onClick={() => setActiveTab('file')}
                disabled={status === 'processing'}
              >
                <FiFile /> File
              </button>
              <button
                className={`agent-tab ${activeTab === 'url' ? 'active' : ''}`}
                onClick={() => setActiveTab('url')}
                disabled={status === 'processing'}
              >
                <FiLink /> URL
              </button>
              <button
                className={`agent-tab ${activeTab === 'research' ? 'active' : ''}`}
                onClick={() => setActiveTab('research')}
                disabled={status === 'processing'}
              >
                <FiSearch /> Research
              </button>
            </div>

            <div className="agent-content">
              {activeTab === 'file' && (
                <div
                  className={`file-dropzone ${isDragging ? 'dragging' : ''} ${selectedFile ? 'has-file' : ''}`}
                  onDragOver={handleDragOver}
                  onDragLeave={handleDragLeave}
                  onDrop={handleDrop}
                  onClick={() => fileInputRef.current?.click()}
                >
                  <input
                    ref={fileInputRef}
                    type="file"
                    onChange={handleFileSelect}
                    accept=".pdf,.txt,.md,.json,.xml,image/*"
                    style={{ display: 'none' }}
                  />
                  {selectedFile ? (
                    <div className="selected-file">
                      <FiFile />
                      <span>{selectedFile.name}</span>
                      <button
                        className="btn btn-icon btn-sm"
                        onClick={(e) => {
                          e.stopPropagation();
                          setSelectedFile(null);
                        }}
                      >
                        <FiX />
                      </button>
                    </div>
                  ) : (
                    <>
                      <FiUpload className="dropzone-icon" />
                      <p>Drop a file here or click to browse</p>
                      <small>Supports PDF, images, text files</small>
                    </>
                  )}
                </div>
              )}

              {activeTab === 'url' && (
                <div className="form-group">
                  <label>Web URL</label>
                  <input
                    type="url"
                    value={url}
                    onChange={(e) => setUrl(e.target.value)}
                    placeholder="https://example.com/article"
                    disabled={status === 'processing'}
                  />
                  <small>Enter the URL of an article or webpage to import</small>
                </div>
              )}

              {activeTab === 'research' && (
                <div className="form-group">
                  <label>Research Query</label>
                  <textarea
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    placeholder="What would you like to research? e.g., 'Best practices for API authentication'"
                    rows={4}
                    disabled={status === 'processing'}
                  />
                  <small>The AI will research this topic and create a knowledge base article</small>
                </div>
              )}
            </div>

            {error && <div className="error">{error}</div>}

            <div className="form-actions">
              <button className="btn" onClick={onClose} disabled={status === 'processing'}>
                Cancel
              </button>
              <button
                className="btn btn-primary"
                onClick={handleProcess}
                disabled={!canProcess() || status === 'processing'}
              >
                {status === 'processing' ? (
                  <>{progress || 'Processing...'}</>
                ) : (
                  <>Process with AI</>
                )}
              </button>
            </div>
          </>
        )}
      </div>
    </div>
  );
}
