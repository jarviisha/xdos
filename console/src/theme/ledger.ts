// The product's theme, the same sheet the dashboard is drawn on. This file is
// a copy of the one in the frontend repository: the console is a separate
// bundle and shares no build with it, and an operator moving between the two
// should not feel they have changed product. When one moves, move the other —
// there is nothing here that checks.
//
import { defineTheme } from '@astryxdesign/core/theme'

// The ledger. A sheet of plain white paper, ruled in grey — written in
// black ink with a ballpoint blue for what is a link or a
// choice, and a red stamp kept for what needs a hand: a figure over its
// limit, a document overdue, data gone stale. Nothing floats: a tile is a
// ruled box on the sheet, not a card above it, and a rule always separates
// two entries rather than decorating one. At night the paper is a lifted
// near-black and the ink an off-white, not the two extremes: a full page of
// figures at maximum contrast glares, and a sheet the same black as the desk
// it lies on is no sheet. What is chosen — the page being read, the segment
// selected — is marked in the ballpoint's own ink, because a shade of the
// paper does not read at either end of the day.
//
// One family of type, Be Vietnam Pro, drawn for Vietnamese diacritics;
// hierarchy is weight and size, never capitals or colour. Figures are
// tabular so a column of money lines up digit under digit (index.css).

// Chart hues in the order the charts use them — blue, orange, teal, purple —
// each mode's steps validated against its own surface for colour-vision
// separation and contrast (dataviz validator, both modes pass).
type Pair = [light: string, dark: string]
const DATA: Record<'blue' | 'orange' | 'teal' | 'purple', Pair> = {
  blue: ['#1F4E9C', '#5C8EE0'],
  orange: ['#C2691A', '#CF7526'],
  teal: ['#0B8F80', '#25A896'],
  purple: ['#6A4CA6', '#9C7CD8'],
}

export const ledgerTheme = defineTheme({
  name: 'ledger',

  color: { accent: ['#1F4E9C', '#8CB0EE'], neutralStyle: 'neutral', contrast: 'high' },

  typography: {
    scale: { base: 14, ratio: 1.2 },
    body: {
      family: 'Be Vietnam Pro',
      fallbacks: '-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif',
    },
    heading: { weight: 'semibold', weights: { 1: 'semibold', 2: 'bold' } },
    code: { family: 'JetBrains Mono', fallbacks: '"SF Mono", ui-monospace, Menlo, monospace' },
  },

  // Crisp corners: a ledger is ruled, not rounded.
  radius: { base: 4, multiplier: 0.5 },

  motion: { fast: 125, medium: 300, slow: 700, ratio: 0.75 },

  tokens: {
    // Paper, and the sheet laid on it
    '--color-background-body': ['#FFFFFF', '#121212'],
    '--color-background-surface': ['#FFFFFF', '#1C1C1C'],
    '--color-background-card': ['#FFFFFF', '#1C1C1C'],
    '--color-background-popover': ['#FFFFFF', '#242424'],
    '--color-background-muted': ['#F2F2F2', '#2B2B2B'],
    '--color-background-inverted': ['#111111', '#E3E3E3'],
    '--color-neutral': ['#11111117', '#E3E3E32E'],
    '--color-overlay': ['#11111180', '#000000CC'],
    '--color-overlay-hover': ['#1111110F', '#E3E3E314'],
    '--color-overlay-pressed': ['#1111111F', '#E3E3E326'],

    // Ruling
    '--color-border': ['#E2E2E2', '#383838'],
    '--color-border-emphasized': ['#8A8A8A', '#7A7A7A'],

    // Ink
    '--color-text-primary': ['#111111', '#E3E3E3'],
    '--color-text-secondary': ['#555555', '#A0A0A0'],
    '--color-text-disabled': ['#A8A8A8', '#6B6B6B'],
    '--color-icon-primary': ['#111111', '#E3E3E3'],
    '--color-icon-secondary': ['#707070', '#949494'],
    '--color-icon-disabled': ['#A8A8A8', '#6B6B6B'],
    '--color-on-light': ['#111111', '#111111'],
    '--color-on-dark': '#FFFFFF',

    // The ballpoint
    '--color-accent': ['#1F4E9C', '#8CB0EE'],
    '--color-accent-muted': ['#1F4E9C1A', '#8CB0EE2E'],
    '--color-on-accent': ['#FFFFFF', '#0F1A2E'],
    '--color-text-accent': ['#1F4E9C', '#8CB0EE'],
    '--color-icon-accent': ['#1F4E9C', '#8CB0EE'],
    '--focus-outline-color': 'var(--color-accent)',

    // The stamp, and the quieter inks beside it
    '--color-error': ['#B8322A', '#F0857A'],
    '--color-error-muted': ['#F5DBD7', '#4A2622'],
    '--color-on-error': ['#7A1F19', '#FBD5D0'],
    '--color-warning': ['#8A5E0C', '#E2B45C'],
    '--color-warning-muted': ['#F3E5C0', '#4A3A16'],
    '--color-on-warning': ['#5C3E06', '#F7E4B8'],
    '--color-success': ['#2E6B3C', '#8CC79A'],
    '--color-success-muted': ['#D6E9D8', '#244131'],
    '--color-on-success': ['#1E4A29', '#CFEAD5'],

    // Effects: the sheet is flat. Only what leaves the sheet — a menu, a
    // popover — casts a shadow, and a slight one.
    '--color-skeleton': ['#E8E8E8', '#333333'],
    '--color-shadow': ['#11111126', '#00000080'],
    '--shadow-low': 'none',
    '--shadow-med': '0 1px 2px var(--color-shadow)',
    '--shadow-high': '0 2px 6px var(--color-shadow), 0 8px 20px var(--color-shadow)',
    '--shadow-inset-hover': 'inset 0 0 0 1px var(--color-border-emphasized)',
    '--shadow-inset-selected': 'inset 0 0 0 2px var(--color-accent)',

    // The number on a tile is written large and heavy; the name on the
    // cover likewise.
    '--text-display-1-weight': 'var(--font-weight-bold)',
    '--text-display-3-weight': 'var(--font-weight-bold)',
    '--text-display-3-leading': '1.1',
    '--text-label-weight': 'var(--font-weight-medium)',
    '--text-supporting-size': '12px',

    // Charts
    '--color-data-categorical-blue': DATA.blue,
    '--color-data-categorical-orange': DATA.orange,
    '--color-data-categorical-teal': DATA.teal,
    '--color-data-categorical-purple': DATA.purple,
    '--color-data-gray-2': ['#BDBDBD', '#6A6A6A'],
    '--color-data-gray-4': ['#707070', '#9E9E9E'],
    // Age buckets: one ink, light to dark, the darkest the oldest; in the
    // dark the same ramp runs towards the pale end so the oldest stays the
    // most visible.
    '--color-data-blue-1': ['#D6E2F5', '#2B4068'],
    '--color-data-blue-2': ['#9DB8E6', '#35528A'],
    '--color-data-blue-3': ['#5F86CC', '#4F78C0'],
    '--color-data-blue-4': ['#2F5BA8', '#86A9E6'],
    '--color-data-blue-5': ['#172F5E', '#C3D6F5'],

    // Categorical fills for badges and tokens, in the same inks
    '--color-background-blue': ['#DCE6F6', '#243654'],
    '--color-border-blue': ['#C3D3EE', '#2F4670'],
    '--color-text-blue': ['#1B3F7E', '#BCD2F5'],
    '--color-icon-blue': ['#1B3F7E', '#BCD2F5'],
    '--color-background-green': ['#D6E9D8', '#244131'],
    '--color-border-green': ['#BFDAC3', '#2F5540'],
    '--color-text-green': ['#1E4A29', '#CFEAD5'],
    '--color-icon-green': ['#1E4A29', '#CFEAD5'],
    '--color-background-yellow': ['#F3E5C0', '#4A3A16'],
    '--color-border-yellow': ['#E6D3A0', '#635020'],
    '--color-text-yellow': ['#5C3E06', '#F7E4B8'],
    '--color-icon-yellow': ['#5C3E06', '#F7E4B8'],
    '--color-background-red': ['#F5DBD7', '#4A2622'],
    '--color-border-red': ['#ECC3BD', '#66332E'],
    '--color-text-red': ['#7A1F19', '#FBD5D0'],
    '--color-icon-red': ['#7A1F19', '#FBD5D0'],
    '--color-background-gray': ['#EDEDED', '#2A2A2A'],
    '--color-border-gray': ['#D4D4D4', '#3D3D3D'],
    '--color-text-gray': ['#3D3D3D', '#D6D6D6'],
    '--color-icon-gray': ['#3D3D3D', '#D6D6D6'],
    '--color-background-orange': ['#F8E0C8', '#4E3218'],
    '--color-border-orange': ['#EECBA6', '#6B4622'],
    '--color-text-orange': ['#6E3D0C', '#F8DDBE'],
    '--color-icon-orange': ['#6E3D0C', '#F8DDBE'],
    '--color-background-teal': ['#D2EAE6', '#1E3F3B'],
    '--color-border-teal': ['#B6DAD4', '#2B5650'],
    '--color-text-teal': ['#144F47', '#C6E8E2'],
    '--color-icon-teal': ['#144F47', '#C6E8E2'],
    '--color-background-purple': ['#E5DEF3', '#352A50'],
    '--color-border-purple': ['#D2C7EA', '#4A3B6C'],
    '--color-text-purple': ['#3F2D6E', '#DDD3F3'],
    '--color-icon-purple': ['#3F2D6E', '#DDD3F3'],
  },

  // The cover, named once for the shell's navigation and the login page's
  // cover panel: a shade off the paper, following the mode — light grey on
  // white by day, black on near-black by night — and ruled off from the sheet.
  localTokens: {
    '--ledger-cover': ['#F5F5F5', '#0B0B0B'],
  },

  components: {
    // The navigation panel is the ledger's cover, in the mode's own ink.
    'app-shell-sidenav': {
      base: {
        backgroundColor: 'var(--ledger-cover)',
        borderRightWidth: '1px',
        borderRightColor: 'var(--color-border)',
      },
    },
    // The page being read is named in the ballpoint's own ink: a rule down the
    // row's left edge, the label and its icon in accent, on a wash of it. The
    // shade of the cover the design system marks it with measures 1.1:1
    // against that cover — no mark at all on a screen at night, and little
    // more by day.
    'side-nav-item': {
      selected: {
        backgroundColor: 'var(--color-accent-muted)',
        color: 'var(--color-text-accent)',
        boxShadow: 'inset 2px 0 0 var(--color-accent)',
        // Named again for the hover, which the row otherwise repaints in the
        // neutral shade and loses the wash under the pointer.
        ':hover': {
          backgroundColor: 'var(--color-accent-muted)',
        },
      },
    },
    // On a phone the same navigation folds into the shell's header bar.
    'app-shell-header': {
      base: {
        backgroundColor: 'var(--ledger-cover)',
        borderBottomWidth: '1px',
        borderBottomColor: 'var(--color-border)',
      },
    },
    // What floats over the sheet — the assistant's window — is a box ruled
    // like a tile, with the slight shadow of a thing lifted off the page.
    popover: {
      base: {
        borderWidth: '1px',
        borderStyle: 'solid',
        borderColor: 'var(--color-border)',
        boxShadow: 'var(--shadow-high)',
      },
    },
    // A tile is a box ruled on the sheet: the rule, the paper, no shadow.
    card: {
      base: {
        boxShadow: 'none',
        borderColor: 'var(--color-border)',
      },
    },
    'clickable-card': {
      base: {
        boxShadow: 'none',
        ':hover': {
          borderColor: 'var(--color-border-emphasized)',
        },
      },
    },
    // Buttons and badges are stamps: square-cornered, the primary in ink.
    button: {
      base: {
        borderRadius: 'var(--radius-element)',
      },
      'variant:secondary': {
        backgroundColor: 'transparent',
        borderWidth: '1px',
        borderStyle: 'solid',
        borderColor: 'var(--color-border-emphasized)',
        ':hover': {
          backgroundColor: 'var(--color-neutral)',
        },
      },
    },
    badge: {
      base: {
        borderRadius: 'var(--radius-inner)',
      },
      'variant:success': {
        backgroundColor: 'var(--color-background-green)',
        color: 'var(--color-text-green)',
      },
      'variant:warning': {
        backgroundColor: 'var(--color-background-yellow)',
        color: 'var(--color-text-yellow)',
      },
      'variant:error': {
        backgroundColor: 'var(--color-background-red)',
        color: 'var(--color-text-red)',
      },
      'variant:info': {
        backgroundColor: 'var(--color-background-blue)',
        color: 'var(--color-text-blue)',
      },
      'variant:neutral': {
        backgroundColor: 'var(--color-background-gray)',
        color: 'var(--color-text-gray)',
      },
    },
    // A choice among a few is a ruled box like the input beside it — the
    // paper, a border, no tray — and the chosen segment is written heavier,
    // in ink, on a wash of it. A shade of the paper was tried first and
    // measured 1.1:1 against the box around it: the segment read as chosen
    // only by its weight, which is not enough at a glance.
    'segmented-control': {
      base: {
        backgroundColor: 'var(--color-background-surface)',
        borderWidth: 'var(--border-width)',
        borderStyle: 'solid',
        borderColor: 'var(--color-border-emphasized)',
        // Half the tray's inset: the border takes the other half. The
        // height is then named outright rather than left to the sum, since
        // a zoomed browser rounds a border and a padding each its own way
        // and the sum lands a pixel short of the input beside it.
        padding: 'calc(var(--spacing-0-5) / 2)',
        boxSizing: 'border-box',
      },
      'size:sm': { height: 'var(--size-element-sm)' },
      'size:md': { height: 'var(--size-element-md)' },
      'size:lg': { height: 'var(--size-element-lg)' },
    },
    'segmented-control-item': {
      selected: {
        backgroundColor: 'var(--color-accent-muted)',
        color: 'var(--color-text-accent)',
        boxShadow: 'none',
      },
    },
    // A header row is ruled off from the entries below it with a heavier
    // line, as a ledger closes its column heads.
    'table-header-cell': {
      base: {
        borderBottomWidth: '2px',
        borderBottomColor: 'var(--color-border-emphasized)',
      },
    },
  },
})
