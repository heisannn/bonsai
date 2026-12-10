import { For, Show } from 'solid-js';
import type { Mod, ScoreSource } from '../api/client.gen';

const GRADE_LABELS: Record<string, string> = {
  XH: 'SS',
  X: 'SS',
  SH: 'S',
};

export function GradeBadge(props: { rank: string }) {
  return (
    <span
      class={['grade', `grade-${props.rank.toLowerCase()}`]}
      title={`Grade ${props.rank}`}
    >
      {GRADE_LABELS[props.rank] ?? props.rank}
    </span>
  );
}

export function ModChips(props: { mods: readonly Mod[] | undefined }) {
  return (
    <Show when={props.mods && props.mods.length > 0}>
      <ul class="mods" aria-label="Mods">
        <For each={props.mods ?? []}>
          {(mod) => <li class="mod">{mod.acronym}</li>}
        </For>
      </ul>
    </Show>
  );
}

export function SourceBadge(props: { source: ScoreSource }) {
  return (
    <span class={['tag', 'source', { 'tag-accent': props.source === 'local' }]}>
      {props.source === 'local' ? 'Local' : 'Bancho'}
    </span>
  );
}
