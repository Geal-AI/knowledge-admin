import { marked } from 'marked';
import TurndownService from 'turndown';

// Configure marked for GFM (GitHub Flavored Markdown)
marked.setOptions({
  gfm: true,
  breaks: true,
});

// Configure turndown for converting HTML back to markdown
const turndownService = new TurndownService({
  headingStyle: 'atx',
  codeBlockStyle: 'fenced',
  bulletListMarker: '-',
});

// Add table support to turndown
turndownService.addRule('table', {
  filter: 'table',
  replacement: function (_content, node) {
    const table = node as HTMLTableElement;
    const rows = Array.from(table.rows);
    if (rows.length === 0) return '';

    let markdown = '\n';

    rows.forEach((row, rowIndex) => {
      const cells = Array.from(row.cells);
      const cellContents = cells.map(cell => cell.textContent?.trim() || '');
      markdown += '| ' + cellContents.join(' | ') + ' |\n';

      // Add header separator after first row
      if (rowIndex === 0) {
        markdown += '| ' + cells.map(() => '---').join(' | ') + ' |\n';
      }
    });

    return markdown + '\n';
  }
});

/**
 * Convert markdown to HTML for the editor
 */
export function markdownToHtml(markdown: string): string {
  if (!markdown) return '';

  // Handle frontmatter - remove it for display but we'll preserve it
  const frontmatterMatch = markdown.match(/^---\n([\s\S]*?)\n---\n/);
  let content = markdown;

  if (frontmatterMatch) {
    content = markdown.slice(frontmatterMatch[0].length);
  }

  return marked.parse(content) as string;
}

/**
 * Convert HTML from the editor back to markdown
 */
export function htmlToMarkdown(html: string): string {
  if (!html) return '';
  return turndownService.turndown(html);
}

/**
 * Extract frontmatter from markdown content
 */
export function extractFrontmatter(markdown: string): { frontmatter: string; content: string } {
  const match = markdown.match(/^(---\n[\s\S]*?\n---\n)/);
  if (match) {
    return {
      frontmatter: match[1],
      content: markdown.slice(match[1].length),
    };
  }
  return {
    frontmatter: '',
    content: markdown,
  };
}

/**
 * Combine frontmatter with markdown content
 */
export function combineFrontmatter(frontmatter: string, content: string): string {
  if (frontmatter) {
    return frontmatter + content;
  }
  return content;
}
