// @ts-check
// The guide of brr as a website: mise run docs builds it into build/, and
// mise run docs:dev shows it while it is written. Its pages are the wiki's,
// in ../wiki; wiki.js says what is taken from them.
const fs = require('node:fs');
const path = require('node:path');
const {themes} = require('prism-react-renderer');
const wiki = require('./wiki');

const repository = 'https://github.com/utluiz/brr';
const version = fs.readFileSync(path.resolve(__dirname, '../VERSION'), 'utf8').trim();

// The icon has one source, the artwork of the app.
fs.mkdirSync(path.join(__dirname, 'static/img'), {recursive: true});
fs.copyFileSync(path.resolve(__dirname, '../assets/icon/icon-small.svg'), path.join(__dirname, 'static/img/logo.svg'));

/** @type {import('@docusaurus/types').Config} */
module.exports = {
  title: 'brr',
  tagline: 'Bulk renaming goes brr',
  favicon: 'img/logo.svg',
  url: 'https://utluiz.github.io',
  baseUrl: '/brr/',
  trailingSlash: false,
  onBrokenLinks: 'throw',
  onBrokenAnchors: 'throw',
  clientModules: ['./src/zoom.js'],

  markdown: {
    // A .md page is plain Markdown, not MDX: {name} in a page is text.
    format: 'detect',
    hooks: {onBrokenMarkdownLinks: 'throw', onBrokenMarkdownImages: 'throw'},
    parseFrontMatter: async (params) => {
      const result = await params.defaultParseFrontMatter(params);
      result.frontMatter = {...wiki.frontMatter(params.filePath), ...result.frontMatter};
      return result;
    },
  },

  presets: [
    [
      'classic',
      /** @type {import('@docusaurus/preset-classic').Options} */
      ({
        docs: {
          path: wiki.folder,
          routeBasePath: '/',
          sidebarPath: './sidebars.js',
          beforeDefaultRemarkPlugins: [wiki.wikiLinks],
          editUrl: ({docPath}) => `${repository}/edit/master/wiki/${docPath}`,
        },
        blog: false,
        pages: false,
        theme: {customCss: './src/css/custom.css'},
      }),
    ],
  ],

  themeConfig:
    /** @type {import('@docusaurus/preset-classic').ThemeConfig} */
    ({
      colorMode: {respectPrefersColorScheme: true},
      navbar: {
        title: 'brr',
        logo: {alt: 'brr', src: 'img/logo.svg'},
        items: [
          {href: `${repository}/releases/latest`, label: 'Download', position: 'right'},
          {href: repository, label: 'GitHub', position: 'right'},
        ],
      },
      footer: {
        links: wiki.footer,
        copyright: `brr ${version}`,
      },
      prism: {
        theme: themes.github,
        darkTheme: themes.dracula,
        additionalLanguages: ['bash', 'json', 'yaml', 'powershell'],
      },
    }),
};
