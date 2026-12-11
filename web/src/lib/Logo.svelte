<script lang="ts">
  // picontrol's logo: a three-blade fan in the theme's primary colour. The
  // same fan, on a dark tile, is web/public/favicon.svg and docs/assets/icon.svg.
  let { class: className = '' }: { class?: string } = $props();
</script>

<svg viewBox="-12 -12 24 24" class="fill-primary {className}" aria-hidden="true">
  <g transform="scale(0.5)">
    <path id="logo-blade" d="M0 0 C-6 -8 -2 -20 10 -21 C16 -21 14 -10 0 0 Z" />
    <use href="#logo-blade" transform="rotate(120)" />
    <use href="#logo-blade" transform="rotate(240)" />
    <circle r="6" class="fill-base-100" />
    <circle r="3.5" />
  </g>
</svg>
