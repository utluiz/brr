// What the website takes from the wiki's pages in ../wiki, so that a page is
// written once, as GitHub's wiki wants it:
//
//   - a page has no front matter and no top heading: its file name is its address,
//   - a link to another page is its file name, without ".md": [Tokens](Tokens),
//   - _Sidebar.md is the menu: a bold line starts a group, a list entry is a page,
//   - _Footer.md is one line of links.
const fs = require('node:fs');
const path = require('node:path');

const folder = path.resolve(__dirname, '../wiki');
const read = (name) => fs.readFileSync(path.join(folder, name), 'utf8');
const links = (text) => [...text.matchAll(/\[([^\]]+)\]\(([^)\s]+)\)/g)].map(([, label, to]) => ({label, to}));

// Every page by its file name.
const pages = new Set(
  fs.readdirSync(folder)
    .filter((name) => name.endsWith('.md') && !name.startsWith('_'))
    .map((name) => name.slice(0, -'.md'.length)),
);

// The menu, as Docusaurus reads one, and each page's title: its words in the menu.
const menu = [];
const titles = {};
for (const line of read('_Sidebar.md').split('\n')) {
  const group = line.match(/^\*\*(.+)\*\*\s*$/);
  if (group) {
    menu.push({type: 'category', label: group[1], collapsible: false, items: []});
    continue;
  }
  for (const {label, to} of links(line)) {
    if (!pages.has(to)) throw new Error(`wiki/_Sidebar.md names ${to}, and wiki/${to}.md is not there`);
    titles[to] = label;
    const entry = {type: 'doc', id: to, label};
    (menu.length ? menu[menu.length - 1].items : menu).push(entry);
  }
}
for (const page of pages) {
  if (!titles[page]) throw new Error(`wiki/${page}.md is not in wiki/_Sidebar.md`);
}

const footer = links(read('_Footer.md')).map(({label, to}) => ({label, href: to}));

// The front matter that a page of the wiki does not carry.
function frontMatter(file) {
  const page = path.basename(file, '.md');
  if (!pages.has(page)) return {};
  if (page === 'Home') return {slug: '/', title: 'Bulk Rename Repeat'};
  return {slug: `/${page.toLowerCase()}`, title: titles[page]};
}

// A remark plugin: a link to a page of the wiki becomes a link to its file,
// which Docusaurus turns into the page's address. Any other link is left as
// it is, so one that names no page fails the build as a broken link.
function wikiLinks() {
  const visit = (node) => {
    if ((node.type === 'link' || node.type === 'definition') && typeof node.url === 'string') {
      const [page, ...anchor] = node.url.split('#');
      if (pages.has(page)) node.url = `./${page}.md${anchor.length ? `#${anchor.join('#')}` : ''}`;
    }
    (node.children || []).forEach(visit);
  };
  return visit;
}

module.exports = {folder, menu, footer, frontMatter, wikiLinks};
