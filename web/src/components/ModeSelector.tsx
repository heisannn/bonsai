import { rulesetLabel, variantLabel } from '../api/format';
import type { Ruleset, RulesetVariant } from '../api/client.gen';
import { Choice } from './Choice';

export const RULESETS: readonly Ruleset[] = ['osu', 'taiko', 'fruits', 'mania'];
export const VARIANTS: readonly RulesetVariant[] = [
  'vanilla',
  'relax',
  'autopilot',
];

export function variantAllowed(
  variant: RulesetVariant,
  ruleset: Ruleset,
): boolean {
  return variant !== 'autopilot' || ruleset === 'osu';
}

export function parseRuleset(value: string | undefined): Ruleset {
  return RULESETS.find((ruleset) => ruleset === value) ?? 'osu';
}

export function parseVariant(
  value: string | undefined,
  ruleset: Ruleset,
): RulesetVariant {
  const variant = VARIANTS.find((item) => item === value) ?? 'vanilla';
  return variantAllowed(variant, ruleset) ? variant : 'vanilla';
}

export function VariantSelector(props: {
  ruleset: Ruleset;
  value: RulesetVariant;
  onChange: (variant: RulesetVariant) => void;
}) {
  return (
    <Choice
      label="Variant"
      value={props.value}
      options={VARIANTS.map((variant) => ({
        value: variant,
        label: variantLabel(variant),
        disabled: !variantAllowed(variant, props.ruleset),
      }))}
      onChange={(variant) => props.onChange(variant)}
    />
  );
}

export function ModeSelector(props: {
  ruleset: Ruleset;
  variant: RulesetVariant;
  onChange: (ruleset: Ruleset, variant: RulesetVariant) => void;
}) {
  return (
    <div class="mode-selector">
      <Choice
        label="Ruleset"
        value={props.ruleset}
        options={RULESETS.map((ruleset) => ({
          value: ruleset,
          label: rulesetLabel(ruleset),
        }))}
        onChange={(ruleset) =>
          props.onChange(
            ruleset,
            variantAllowed(props.variant, ruleset) ? props.variant : 'vanilla',
          )
        }
      />
      <VariantSelector
        ruleset={props.ruleset}
        value={props.variant}
        onChange={(variant) => props.onChange(props.ruleset, variant)}
      />
    </div>
  );
}
