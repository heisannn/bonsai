import {
  SegmentedControl,
  SegmentedControlIndicator,
  SegmentedControlItem,
} from '@ui-sdk/solid/segmented-control';
import { For } from 'solid-js';

export interface ChoiceOption<T extends string> {
  value: T;
  label: string;
  disabled?: boolean;
}

export function Choice<T extends string>(props: {
  label: string;
  value: T;
  options: readonly ChoiceOption<T>[];
  onChange: (value: T) => void;
}) {
  return (
    <SegmentedControl
      class="choice"
      aria-label={props.label}
      value={props.value}
      onValueChange={(next) => {
        if (next !== null) props.onChange(next as T);
      }}
    >
      <SegmentedControlIndicator class="choice-indicator" />
      <For each={props.options}>
        {(option) => (
          <SegmentedControlItem
            class="choice-item"
            value={option.value}
            disabled={option.disabled}
          >
            {option.label}
          </SegmentedControlItem>
        )}
      </For>
    </SegmentedControl>
  );
}
