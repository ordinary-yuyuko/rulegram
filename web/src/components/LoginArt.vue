<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AppIcon from './AppIcon.vue'
import { PATHS } from './icons'

defineProps<{ step: number }>()

const { t } = useI18n()
const steps = ['login.step1', 'login.step2', 'login.step3']
</script>

<template>
  <section class="art" :aria-label="t('login.flow')">
    <div class="art-top">
      <span><AppIcon name="shield" :size="15" />{{ t('nav.access') }}</span>
      <span class="mono">RG/AUTH—01</span>
    </div>
    <div class="intro">
      <div class="eyebrow mono"><span>01—03</span> / {{ t('login.flow') }}</div>
      <div class="wordmark" aria-hidden="true">Telegram<span> →</span><br /><b>rulegram<span>_</span></b></div>
    </div>
    <svg class="diagram" viewBox="0 0 548 244" fill="none" aria-hidden="true">
      <defs>
        <pattern id="art-grid" width="13" height="13" patternUnits="userSpaceOnUse">
          <circle cx="1" cy="1" r=".65" fill="var(--art-grid)" />
        </pattern>
        <radialGradient id="art-glow">
          <stop stop-color="var(--accent)" stop-opacity=".16" />
          <stop offset="1" stop-color="var(--accent)" stop-opacity="0" />
        </radialGradient>
      </defs>
      <rect x="10" y="8" width="528" height="224" fill="url(#art-grid)" rx="9" />
      <rect x="10" y="8" width="528" height="224" fill="url(#art-glow)" />
      <g stroke="var(--art-grid)">
        <path d="M14 27V13h14m492 0h14v14M14 214v14h14m492 0h14v-14" />
        <path d="M30 120h487m-243-104v212" stroke-dasharray="2 5" />
        <circle cx="274" cy="120" r="88" />
        <circle cx="274" cy="120" r="73" stroke-dasharray="2 4" />
        <circle cx="274" cy="120" r="106" stroke-dasharray="1 7" />
      </g>
      <g stroke="var(--art-wire)" stroke-width="1.3">
        <path d="M88 73h64l26 26h41m-131 48h74l18-18h39m110-11h53l38-38h38m-129 60h45l33 33h50" />
        <path d="M91 176h49l20-20h52m118-64h50l12-12h38" opacity=".38" />
        <circle cx="88" cy="73" r="3" fill="var(--art)" />
        <circle cx="88" cy="147" r="3" fill="var(--art)" />
        <circle cx="458" cy="80" r="3" fill="var(--art)" />
        <circle cx="457" cy="173" r="3" fill="var(--art)" />
      </g>
      <path d="M235 68h78l13 13v78l-13 13h-78l-13-13V81l13-13Z" fill="var(--art-inner)" stroke="var(--accent)" stroke-width="1.35" />
      <path d="M243 77h62l12 12v62l-12 12h-62l-12-12V89l12-12Z" stroke="var(--accent)" stroke-opacity=".34" />
      <g
        transform="translate(250 96) scale(2)"
        stroke="var(--accent)"
        stroke-width="1.15"
        stroke-linecap="round"
        stroke-linejoin="round"
        v-html="PATHS.telegram"
      />
      <g fill="var(--accent)">
        <circle cx="184" cy="99" r="2.8" />
        <circle cx="405" cy="95" r="2.8" />
        <rect x="272" y="30" width="4" height="4" />
        <rect x="272" y="206" width="4" height="4" />
      </g>
      <g class="diagram-text">
        <text x="44" y="61">BROWSER</text>
        <text x="44" y="135">REQUEST</text>
        <text x="462" y="67">BOT</text>
        <text x="451" y="194">SESSION</text>
      </g>
    </svg>
    <ol class="steps">
      <li v-for="(s, i) in steps" :key="s" :class="{ on: i === step }" :aria-current="i === step ? 'step' : undefined">
        <span class="mono">0{{ i + 1 }}</span><b>{{ t(s) }}</b>
      </li>
    </ol>
  </section>
</template>

<style scoped>
.art {
  background: var(--paper-grain), linear-gradient(140deg, var(--art-from), var(--art) 64%);
  border: 1px solid var(--art-grid);
  border-radius: 10px;
  overflow: hidden;
  min-width: 0;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
}
.art-top {
  padding: 12px 17px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 7px;
  border-bottom: 1px solid var(--art-grid);
  color: var(--soft);
  font-size: 11px;
}
.art-top > span:first-child {
  display: flex;
  align-items: center;
  gap: 7px;
}
.art-top .icon {
  color: var(--accent);
}
.art-top > .mono {
  font-size: 10px;
  letter-spacing: 0.05em;
  color: var(--muted);
}
.intro {
  padding: 30px 27px 7px;
}
.eyebrow {
  color: var(--muted);
  font-size: 11px;
  letter-spacing: 0.04em;
  margin-bottom: 9px;
}
.eyebrow span {
  color: var(--accent);
  font-weight: 650;
}
.wordmark {
  font: 500 clamp(38px, 4.7vw, 72px) / 0.94 var(--mono);
  letter-spacing: -0.1em;
  color: var(--soft);
  margin-left: -3px;
}
.wordmark > span {
  color: var(--accent);
  font-size: 0.64em;
  vertical-align: 11%;
  opacity: 0.77;
}
.wordmark b {
  font-weight: 650;
  color: var(--ink);
}
.wordmark b span {
  color: var(--accent);
  margin-left: 2px;
}
.diagram {
  display: block;
  margin: 0 15px;
  width: calc(100% - 30px);
  max-height: 251px;
  flex: 1 0 auto;
}
.diagram-text {
  fill: var(--soft);
  font: 9px var(--mono);
  letter-spacing: 0.11em;
}
.steps {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  margin: 0;
  padding: 0;
  list-style: none;
  border-top: 1px solid var(--art-grid);
  background: color-mix(in srgb, var(--art) 75%, var(--side));
}
.steps li {
  min-width: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  padding: 13px 5px;
  font-size: 11px;
  color: var(--muted);
  line-height: 1.25;
}
.steps .mono {
  border: 1px solid var(--art-grid);
  padding: 2px 4px;
  border-radius: 3px;
  font-size: 10px;
}
.steps li + li {
  border-left: 1px solid var(--art-grid);
}
.steps .on {
  background: color-mix(in srgb, var(--accent) 10%, var(--art));
  color: var(--accent);
}
@media (max-width: 650px) {
  .intro {
    padding: 14px 15px 2px;
  }
  .wordmark {
    font-size: 37px;
  }
  .diagram {
    max-height: 162px;
  }
  .art-top {
    padding: 6px 11px;
  }
  .steps li {
    font-size: 10px;
    padding: 7px 2px;
    gap: 4px;
  }
}
</style>
