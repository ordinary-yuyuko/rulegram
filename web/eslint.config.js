import js from '@eslint/js'
import { globalIgnores } from 'eslint/config'
import pluginVue from 'eslint-plugin-vue'
import { defineConfigWithVueTs, vueTsConfigs } from '@vue/eslint-config-typescript'

const colourLiteral = 'take colours from theme/tokens.ts'

const untranslatable = [
  '(', ')', ',', '.', '&', '+', '-', '=', '*', '/', '#', '%', '!', '?', ':', '[', ']', '{', '}', '<', '>', '·', '•', '‐', '–', '—', '−', '|',
  '◆', '@', '→', '↑', '↓', '↵', '…', '"',
  'Madoumaki', 'madoumaki', 'MADOUMAKI', '魔導巻', 'GRIMOIRE', 'SCRIPTUM', 'OpenRouter', 'GitHub', 'BYOK',
  'User-Agent', 'HTTP-Referer', 'X-OpenRouter-Title', 'ID', 'AUTH', 'Esc', 'dirty', 'money', 'ms', 'v',
  'socks5://user:pass@127.0.0.1:1080',
  '0', '1', '2', '3', '4', '5', '6', '7', '8', '9',
]

export default defineConfigWithVueTs(
  { name: 'app/files', files: ['**/*.{vue,ts,mts}'] },
  globalIgnores(['dist/**', 'mock-public/**', 'src/api/gen/**']),
  js.configs.recommended,
  pluginVue.configs['flat/recommended'],
  vueTsConfigs.strictTypeChecked,
  vueTsConfigs.stylisticTypeChecked,
  {
    name: 'app/rules',
    languageOptions: {
      parserOptions: {
        projectService: { allowDefaultProject: ['openapi-ts.config.ts', 'eslint.config.js'] },
      },
    },
    linterOptions: { reportUnusedDisableDirectives: 'error' },
    rules: {
      eqeqeq: 'error',
      'no-console': 'error',
      '@typescript-eslint/consistent-type-definitions': 'off',
      '@typescript-eslint/no-unnecessary-condition': 'off',
      '@typescript-eslint/prefer-nullish-coalescing': ['error', { ignorePrimitives: { string: true, boolean: true } }],
      '@typescript-eslint/no-unused-vars': ['error', { argsIgnorePattern: '^_', varsIgnorePattern: '^_', ignoreRestSiblings: true }],
      '@typescript-eslint/restrict-template-expressions': ['error', { allowNumber: true, allowBoolean: true }],
      'vue/block-lang': ['error', { script: { lang: 'ts' } }],
      'vue/component-api-style': ['error', ['script-setup']],
      'vue/define-macros-order': 'error',
      'vue/no-bare-strings-in-template': ['error', { allowlist: untranslatable }],
      'vue/no-undef-components': ['error', { ignorePatterns: ['^Router(View|Link)$'] }],
      'vue/no-unused-emit-declarations': 'error',
      'vue/no-unused-refs': 'error',
      'vue/no-useless-mustaches': 'error',
      'vue/no-useless-v-bind': 'error',
      'vue/prefer-true-attribute-shorthand': 'error',
      'vue/require-default-prop': 'off',
      'vue/require-typed-ref': 'error',
      'no-restricted-imports': ['error', { patterns: [{ group: ['**/mock', '**/mock/**'], message: 'only the mock entry and tests may load mock data' }] }],
      'no-restricted-syntax': [
        'error',
        { selector: 'Literal[value=/#[0-9a-fA-F]{3,8}\\b/]', message: colourLiteral },
        { selector: 'TemplateElement[value.raw=/#[0-9a-fA-F]{6}\\b/]', message: colourLiteral },
      ],
    },
  },
  {
    name: 'app/theme',
    files: ['src/theme/**'],
    rules: { 'no-restricted-syntax': 'off' },
  },
  {
    name: 'app/mock',
    files: ['src/mock/**'],
    rules: { 'no-restricted-imports': 'off' },
  },
  {
    name: 'app/tests',
    files: ['**/*.test.ts', 'src/testing/**'],
    rules: {
      '@typescript-eslint/no-empty-function': 'off',
      '@typescript-eslint/no-non-null-assertion': 'off',
      'no-restricted-imports': 'off',
      'no-restricted-syntax': 'off',
      'no-restricted-globals': [
        'error',
        { name: 'setTimeout', message: 'tests must not wait on real time; use fake timers' },
        { name: 'setInterval', message: 'tests must not wait on real time; use fake timers' },
      ],
      'vue/multi-word-component-names': 'off',
      'vue/one-component-per-file': 'off',
    },
  },
)
