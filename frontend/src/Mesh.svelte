<svg viewBox="0 0 380 174" class="mesh" fill="none" aria-hidden="true">
  <defs>
    <pattern id="grid" width="44" height="25.4" patternUnits="userSpaceOnUse">
      <path d="M0 0L44 25.4M44 0L0 25.4" stroke="#92b6f6" opacity=".28" stroke-width=".7" />
    </pattern>
    <linearGradient id="top" x2=".9" y2=".8">
      <stop stop-color="#fff" /><stop offset="1" stop-color="#dceaff" />
    </linearGradient>
    <linearGradient id="face">
      <stop stop-color="#98bafe" /><stop offset="1" stop-color="#6895ff" />
    </linearGradient>
    <linearGradient id="side">
      <stop stop-color="#3767ed" /><stop offset="1" stop-color="#1c48cf" />
    </linearGradient>
    <g id="unit" stroke-linejoin="round" stroke-width="2">
      <path d="M-44 0L0 25.4V39L-44 13.6Z" fill="url(#face)" stroke="#75a1ff" />
      <path d="M44 0L0 25.4V39L44 13.6Z" fill="url(#side)" stroke="#315ee6" />
      <path d="M-44 0L0-25.4L44 0L0 25.4Z" fill="url(#top)" stroke="#fff" />
      <path d="M-35 11L-19 20" stroke="#e6efff" stroke-linecap="round" />
      <circle cx="31" cy="14" r="1.6" fill="#7bfadf" /><circle cx="36" cy="11" r="1.6" fill="white" />
    </g>
    <g id="stack">
      <path d="M-57 28L0-5L57 28L0 61Z" fill="#b9d1ff" opacity=".68" />
      <use href="#unit" y="14" /><use href="#unit" y="-6" /><use href="#unit" y="-26" />
      <g transform="matrix(.85 .49 -.85 .49 0 -26)" fill="#477bff">
        {#each [-10, 0, 10] as x}{#each [-10, 0, 10] as y}<circle
              cx={x}
              cy={y}
              r="3.3"
              opacity={y === 0 || x === 0 ? 1 : 0.32}
            />{/each}{/each}
      </g>
    </g>
  </defs>
  <path d="M0 0H380V174H0Z" fill="url(#grid)" />
  <g stroke="#618fff" stroke-width="1.8" stroke-linejoin="round">
    <path d="M0 127L110 64L221 128L321 70L389 110M132 189L239 127M240 -10L310 30V58" />
    <path d="M57 94L12 68M160 93L253 40M269 99L381 164" stroke-dasharray="4 4" />
    {#each [[57, 94], [161, 93], [221, 128], [305, 120], [260, 2], [15, 68]] as p}
      <ellipse cx={p[0]} cy={p[1]} rx="6" ry="3.7" fill="white" />
    {/each}
  </g>
  <use href="#stack" transform="translate(123 64) scale(.88)" />
  <use href="#stack" transform="translate(291 74) scale(1.12)" />
</svg>
