/**
 * A default rate that the link does not carry is lowered to what it does: nobody
 * typed it, so it must not be an error. What somebody did type stays, and is one.
 */
import { useEffect } from 'react';
import type { FieldPath, FieldPathValue, FieldValues, UseFormReturn } from 'react-hook-form';
import { isAbove } from '../lib/linkLimits';

export function useLoweredDefault<T extends FieldValues>(
  form: UseFormReturn<T>,
  field: FieldPath<T>,
  usual: number,
  limit: number | undefined,
): void {
  const { isDirty } = form.getFieldState(field, form.formState);
  useEffect(() => {
    if (
      limit !== undefined &&
      isAbove(usual, limit) &&
      form.getValues(field) === usual &&
      !isDirty
    ) {
      const lowered = Math.floor(limit * 100) / 100;
      form.setValue(field, lowered as FieldPathValue<T, typeof field>, { shouldValidate: true });
    }
  }, [form, field, usual, limit, isDirty]);
}
