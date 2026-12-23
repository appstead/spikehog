import { Eye, EyeOff, Lock } from 'lucide-preact';
import { useState } from 'preact/hooks';

import { t } from '../i18n';

export type PasswordFieldProps = {
  readonly id: string;
  readonly label: string;
  readonly value: string;
  readonly onInput: (value: string) => void;
  readonly autoComplete: 'current-password' | 'new-password';
  readonly autoFocus?: boolean;
  readonly invalid?: boolean;
  readonly describedBy?: string;
  readonly canReveal?: boolean;
};

export function PasswordField(props: PasswordFieldProps) {
  const [shown, setShown] = useState(false);

  // the same element either way: Preact only flips its type, so focus and caret stay
  const inputProps = {
    id: props.id,
    value: props.value,
    autoComplete: props.autoComplete,
    autoFocus: props.autoFocus === true,
    spellcheck: false,
    'aria-invalid': props.invalid === true,
    'aria-describedby': props.describedBy,
    onInput: (e: Event) => {
      if (e.currentTarget instanceof HTMLInputElement) {
        props.onInput(e.currentTarget.value);
      }
    },
  };

  return (
    <div class="field">
      <label class="field-label" for={props.id}>
        {props.label}
      </label>
      <div class={props.invalid === true ? 'input input-invalid' : 'input'}>
        <Lock size={16} aria-hidden="true" />
        {shown ? <input type="text" {...inputProps} /> : <input type="password" {...inputProps} />}
        {props.canReveal === true && (
          <button
            type="button"
            class="icon-button"
            aria-label={shown ? t('password.hide') : t('password.show')}
            aria-pressed={shown}
            onClick={() => {
              setShown(!shown);
            }}
          >
            {shown ? <EyeOff size={16} /> : <Eye size={16} />}
          </button>
        )}
      </div>
    </div>
  );
}
