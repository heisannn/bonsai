import { Show } from 'solid-js';

export function Pager(props: {
  page: number;
  totalPages?: number;
  hasNext: boolean;
  onPage: (page: number) => void;
}) {
  return (
    <nav class="pager" aria-label="Pagination">
      <button
        type="button"
        class="button"
        disabled={props.page <= 1}
        onClick={() => props.onPage(props.page - 1)}
      >
        Previous
      </button>
      <span class="pager-status num">
        Page {props.page}
        <Show when={props.totalPages}>{(total) => <> of {total()}</>}</Show>
      </span>
      <button
        type="button"
        class="button"
        disabled={!props.hasNext}
        onClick={() => props.onPage(props.page + 1)}
      >
        Next
      </button>
    </nav>
  );
}
