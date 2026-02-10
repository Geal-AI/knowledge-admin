import { useState } from 'react';
import { FiFolder, FiFile, FiFilePlus, FiChevronRight, FiChevronDown, FiTrash2 } from 'react-icons/fi';
import type { FileNode } from '../api';

interface FileTreeProps {
  nodes: FileNode[];
  selectedPath?: string;
  onSelect: (path: string) => void;
  onDelete?: (path: string) => void;
  onCreateFile?: (directory: string) => void;
}

export function FileTree({ nodes, selectedPath, onSelect, onDelete, onCreateFile }: FileTreeProps) {
  return (
    <div className="file-tree">
      {nodes?.map((node) => (
        <FileTreeNode
          key={node.path}
          node={node}
          selectedPath={selectedPath}
          onSelect={onSelect}
          onDelete={onDelete}
          onCreateFile={onCreateFile}
          depth={0}
        />
      ))}
    </div>
  );
}

interface FileTreeNodeProps {
  node: FileNode;
  selectedPath?: string;
  onSelect: (path: string) => void;
  onDelete?: (path: string) => void;
  onCreateFile?: (directory: string) => void;
  depth: number;
}

function FileTreeNode({ node, selectedPath, onSelect, onDelete, onCreateFile, depth }: FileTreeNodeProps) {
  const [expanded, setExpanded] = useState(depth < 2);
  const isDirectory = node.type === 'directory';
  const isSelected = selectedPath === node.path;
  const isMarkdown = node.name.endsWith('.md');

  const handleClick = () => {
    if (isDirectory) {
      setExpanded(!expanded);
    } else if (isMarkdown) {
      onSelect(node.path);
    }
  };

  return (
    <div className="tree-node">
      <div
        className={`tree-item ${isSelected ? 'selected' : ''} ${!isMarkdown && !isDirectory ? 'disabled' : ''}`}
        style={{ paddingLeft: `${depth * 16 + 8}px` }}
        onClick={handleClick}
      >
        <span className="tree-icon">
          {isDirectory ? (
            expanded ? <FiChevronDown /> : <FiChevronRight />
          ) : null}
        </span>
        <span className="tree-icon">
          {isDirectory ? <FiFolder /> : <FiFile />}
        </span>
        <span className="tree-name">{node.name}</span>
        <span className="tree-actions">
          {isDirectory && onCreateFile && (
            <button
              className="tree-action"
              onClick={(e) => {
                e.stopPropagation();
                onCreateFile(node.path);
              }}
              title="New file"
            >
              <FiFilePlus />
            </button>
          )}
          {isMarkdown && onDelete && (
            <button
              className="tree-action danger"
              onClick={(e) => {
                e.stopPropagation();
                if (confirm(`Delete ${node.name}?`)) {
                  onDelete(node.path);
                }
              }}
              title="Delete"
            >
              <FiTrash2 />
            </button>
          )}
        </span>
      </div>
      {isDirectory && expanded && node.children && (
        <div className="tree-children">
          {node.children.map((child) => (
            <FileTreeNode
              key={child.path}
              node={child}
              selectedPath={selectedPath}
              onSelect={onSelect}
              onDelete={onDelete}
              onCreateFile={onCreateFile}
              depth={depth + 1}
            />
          ))}
        </div>
      )}
    </div>
  );
}
