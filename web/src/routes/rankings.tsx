import { Title } from '@solidjs/meta';
import { useSearchParams } from '@solidjs/router';
import { Field, FieldLabel } from '@ui-sdk/solid/field';
import { Input } from '@ui-sdk/solid/input';
import { createMemo, createSignal, Errored, For, Loading, Show } from 'solid-js';
import { getRankings } from '../api/client';
import {
  formatAccuracy,
  formatPP,
  formatRank,
  formatScore,
  rulesetLabel,
  variantLabel,
} from '../api/format';
import type {
  RankingType,
  Ruleset,
  RulesetVariant,
  UserStatisticsWithUser,
} from '../api/types';
import { Choice } from '../components/Choice';
import { LoadError } from '../components/LoadError';
import {
  ModeSelector,
  parseRuleset,
  parseVariant,
} from '../components/ModeSelector';
import { Pager } from '../components/Pager';

const PAGE_SIZE = 50;
const MAX_PAGE = Math.floor(10000 / PAGE_SIZE) + 1;

type RankingParams = {
  mode: string;
  variant: string;
  type: string;
  country: string;
  page: string;
};

function normalizeCountry(value: string | undefined): string {
  const code = (value ?? '').trim().toUpperCase();
  return /^[A-Z]{2}$/.test(code) ? code : '';
}

function RankingRow(props: {
  row: UserStatisticsWithUser;
  position: number;
  type: RankingType;
  byCountry: boolean;
}) {
  const rank = () =>
    (props.byCountry ? props.row.country_rank : props.row.global_rank) ??
    props.position;
  const grades = () => props.row.grade_counts;
  return (
    <tr>
      <td class="num rank-cell">{formatRank(rank())}</td>
      <td>
        <a class="player" href={`/users/${props.row.user.id}`}>
          <img
            class="avatar"
            src={props.row.user.avatar_url}
            alt=""
            width="28"
            height="28"
            loading="lazy"
          />
          <span class="tag">{props.row.user.country_code}</span>
          <span class="player-name">{props.row.user.username}</span>
        </a>
      </td>
      <td class="num">{formatAccuracy(props.row.hit_accuracy, 'percent')}</td>
      <td class="num">{formatScore(props.row.play_count)}</td>
      <td class="num col-primary">
        {props.type === 'score'
          ? formatScore(props.row.ranked_score)
          : formatPP(props.row.pp)}
      </td>
      <td class="num">{formatScore(grades().ssh + grades().ss)}</td>
      <td class="num">{formatScore(grades().sh + grades().s)}</td>
      <td class="num">{formatScore(grades().a)}</td>
    </tr>
  );
}

function Leaderboard(props: {
  mode: Ruleset;
  variant: RulesetVariant;
  type: RankingType;
  country: string;
  page: number;
  onPage: (page: number) => void;
}) {
  const rankings = createMemo(() =>
    getRankings(props.mode, props.type, {
      variant: props.variant,
      country: props.country || undefined,
      page: props.page,
      limit: PAGE_SIZE,
    }),
  );
  const totalPages = () =>
    Math.min(Math.ceil(rankings().total / PAGE_SIZE), MAX_PAGE);

  return (
    <>
      <Show
        when={rankings().ranking.length > 0}
        fallback={<p class="muted">No players ranked here yet.</p>}
      >
        <div class="table-wrap">
          <table
            class="table"
            aria-label={
              props.country ? `${props.country} rankings` : 'Global rankings'
            }
          >
            <thead>
              <tr>
                <th scope="col">Rank</th>
                <th scope="col">Player</th>
                <th scope="col" class="num">
                  Accuracy
                </th>
                <th scope="col" class="num">
                  Play count
                </th>
                <th scope="col" class="num col-primary">
                  {props.type === 'score' ? 'Ranked score' : 'Performance'}
                </th>
                <th scope="col" class="num">
                  SS
                </th>
                <th scope="col" class="num">
                  S
                </th>
                <th scope="col" class="num">
                  A
                </th>
              </tr>
            </thead>
            <tbody>
              <For each={rankings().ranking}>
                {(row, index) => (
                  <RankingRow
                    row={row}
                    position={(props.page - 1) * PAGE_SIZE + index() + 1}
                    type={props.type}
                    byCountry={props.country !== ''}
                  />
                )}
              </For>
            </tbody>
          </table>
        </div>
      </Show>
      <Show when={rankings().total > 0}>
        <Pager
          page={props.page}
          totalPages={totalPages()}
          hasNext={props.page < totalPages()}
          onPage={(page) => props.onPage(page)}
        />
      </Show>
    </>
  );
}

export default function Rankings() {
  const [params, setParams] = useSearchParams<RankingParams>();
  const mode = createMemo(() => parseRuleset(params.mode));
  const variant = createMemo(() => parseVariant(params.variant, mode()));
  const type = createMemo<RankingType>(() =>
    params.type === 'score' ? 'score' : 'performance',
  );
  const country = createMemo(() => normalizeCountry(params.country));
  const page = createMemo(() =>
    Math.max(1, Number.parseInt(params.page ?? '', 10) || 1),
  );
  const [countryDraft, setCountryDraft] = createSignal(
    () => params.country ?? '',
  );

  return (
    <section class="rankings-page">
      <Title>
        {`${rulesetLabel(mode())} ${variantLabel(variant())} rankings · bonsai`}
      </Title>
      <h1>Rankings</h1>
      <div class="toolbar">
        <ModeSelector
          ruleset={mode()}
          variant={variant()}
          onChange={(nextMode, nextVariant) =>
            setParams({ mode: nextMode, variant: nextVariant, page: null })
          }
        />
        <Choice
          label="Ranking type"
          value={type()}
          options={[
            { value: 'performance', label: 'Performance' },
            { value: 'score', label: 'Score' },
          ]}
          onChange={(next) => setParams({ type: next, page: null })}
        />
        <form
          class="filter-form"
          onSubmit={(event) => {
            event.preventDefault();
            setParams({
              country: normalizeCountry(countryDraft()) || null,
              page: null,
            });
          }}
        >
          <Field class="filter-field">
            <FieldLabel>Country</FieldLabel>
            <Input
              value={countryDraft()}
              onValueChange={(value) => setCountryDraft(value)}
              maxlength={2}
              placeholder="e.g. JP"
              autocomplete="off"
            />
          </Field>
          <button type="submit" class="button">
            Filter
          </button>
          <Show when={country()}>
            <button
              type="button"
              class="button button-ghost"
              onClick={() => {
                setCountryDraft('');
                setParams({ country: null, page: null });
              }}
            >
              Clear country
            </button>
          </Show>
        </form>
      </div>
      <Errored
        fallback={(error, reset) => (
          <LoadError what="rankings" error={error()} reset={reset} />
        )}
      >
        <Loading
          fallback={<p class="muted">Loading rankings…</p>}
          on={[mode(), variant(), type(), country(), page()]}
        >
          <Leaderboard
            mode={mode()}
            variant={variant()}
            type={type()}
            country={country()}
            page={page()}
            onPage={(next) => setParams({ page: next > 1 ? next : null })}
          />
        </Loading>
      </Errored>
    </section>
  );
}
