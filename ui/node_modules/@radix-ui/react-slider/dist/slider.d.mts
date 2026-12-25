import * as React from 'react';
import { Primitive } from '@radix-ui/react-primitive';
import type { Scope } from '@radix-ui/react-context';
declare const Orientation: {
    readonly Vertical: "vertical";
    readonly Horizontal: "horizontal";
};
declare const Direction: {
    readonly LTR: "ltr";
    readonly RTL: "rtl";
};
type Orientation = (typeof Orientation)[keyof typeof Orientation];
type Direction = (typeof Direction)[keyof typeof Direction];
type ThumbAlignment = 'edge' | 'edge-proportional' | 'center';
declare global {
    interface FocusOptions {
        /**
         * A boolean value that should be set to `true` to force, or `false` to prevent
         * visible indication that the element is focused. If the property is not
         * specified, a browser will provide visible indication if it determines
         * that this would improve accessibility for users.
         *
         * @see
         * https://developer.mozilla.org/en-US/docs/Web/API/HTMLElement/focus#focusvisible
         */
        focusVisible?: boolean | undefined;
    }
}
type ScopedProps<P> = P & {
    __scopeSlider?: Scope | undefined;
};
declare const createSliderScope: import("@radix-ui/react-context").CreateScope;
interface SliderProps extends Omit<SliderOrientationProps, keyof SliderOrientationPrivateProps | 'defaultValue'> {
    name?: string | undefined;
    disabled?: boolean | undefined;
    orientation?: Orientation | undefined;
    dir?: Direction | undefined;
    min?: number | undefined;
    max?: number | undefined;
    step?: number | undefined;
    minStepsBetweenThumbs?: number | undefined;
    /**
     * When `true`, thumbs keep their relative order and won't cross over one
     * another while dragging. Each thumb is constrained to the values of its
     * neighbors instead of swapping positions when dragged past them.
     *
     * @defaultValue false
     */
    preserveThumbOrder?: boolean | undefined;
    value?: number[] | undefined;
    defaultValue?: number[] | undefined;
    onValueChange?: {
        bivarianceHack(value: number[]): void;
    }['bivarianceHack'] | undefined;
    onValueCommit?: {
        bivarianceHack(value: number[]): void;
    }['bivarianceHack'] | undefined;
    inverted?: boolean | undefined;
    /**
     * How thumbs are positioned at the slider's edges and how they follow the
     * pointer while dragging.
     *
     * - `'edge-proportional'`: Thumbs stop at the slider's edges, staying within
     *   its bounds. The value is proportional to the pointer's position along the
     *   whole slider, so pressing 25% of the way along always sets 25% of the
     *   range, regardless of thumb size or where a thumb was grabbed. To stay
     *   within bounds, a dragged thumb moves slightly less than the pointer.
     * - `'edge'`: Thumbs stop at the slider's edges, staying within its bounds.
     *   Pressing the track moves a thumb's center to the pointer, and a dragged
     *   thumb keeps the point where it was grabbed under the pointer.
     * - `'center'`: Thumbs are centered on the slider's edges at the minimum and
     *   maximum values, extending past them.
     *
     * @defaultValue 'edge-proportional'
     */
    thumbAlignment?: ThumbAlignment | undefined;
    form?: string | undefined;
}
declare const Slider: React.ForwardRefExoticComponent<SliderProps & React.RefAttributes<HTMLSpanElement>>;
type SliderOrientationPrivateProps = {
    orientation: Orientation;
    min: number;
    max: number;
    inverted: boolean;
    thumbAlignment: ThumbAlignment;
    onSlideStart?: {
        bivarianceHack(value: number, thumbIndex: number): void;
    }['bivarianceHack'] | undefined;
    onSlideMove?: {
        bivarianceHack(value: number): void;
    }['bivarianceHack'] | undefined;
    onSlideEnd?: (() => void) | undefined;
    onHomeKeyDown(event: React.KeyboardEvent): void;
    onEndKeyDown(event: React.KeyboardEvent): void;
    onStepKeyDown(step: {
        event: React.KeyboardEvent;
        direction: number;
    }): void;
};
interface SliderOrientationProps extends Omit<SliderImplProps, keyof SliderImplPrivateProps>, SliderOrientationPrivateProps {
    dir?: Direction | undefined;
}
type PrimitiveSpanProps = React.ComponentPropsWithoutRef<typeof Primitive.span>;
type SliderImplPrivateProps = {
    onThumbPointerDown(event: React.PointerEvent, thumb: HTMLSpanElement): void;
    onSlideStart(event: React.PointerEvent): void;
    onSlideMove(event: React.PointerEvent): void;
    onSlideEnd(event: React.PointerEvent): void;
    onHomeKeyDown(event: React.KeyboardEvent): void;
    onEndKeyDown(event: React.KeyboardEvent): void;
    onStepKeyDown(event: React.KeyboardEvent): void;
};
interface SliderImplProps extends PrimitiveSpanProps, SliderImplPrivateProps {
}
interface SliderTrackProps extends PrimitiveSpanProps {
}
declare const SliderTrack: React.ForwardRefExoticComponent<SliderTrackProps & React.RefAttributes<HTMLSpanElement>>;
interface SliderRangeProps extends PrimitiveSpanProps {
    /**
     * The value the range fills from when the slider has a single thumb, such as
     * `0` for a slider from `-100` to `100`. Ignored when there are multiple thumbs.
     *
     * @defaultValue min
     */
    origin?: number | undefined;
}
declare const SliderRange: React.ForwardRefExoticComponent<SliderRangeProps & React.RefAttributes<HTMLSpanElement>>;
interface SliderThumbProviderProps {
    name?: string | undefined;
    children?: React.ReactNode | undefined;
}
declare function SliderThumbProvider(props: ScopedProps<SliderThumbProviderProps>): React.JSX.Element;
interface SliderThumbTriggerProps extends PrimitiveSpanProps {
}
declare const SliderThumbTrigger: React.ForwardRefExoticComponent<SliderThumbTriggerProps & React.RefAttributes<HTMLSpanElement>>;
interface SliderThumbProps extends SliderThumbTriggerProps {
    name?: string | undefined;
}
declare const SliderThumb: React.ForwardRefExoticComponent<SliderThumbProps & React.RefAttributes<HTMLSpanElement>>;
type PrimitiveInputProps = React.ComponentPropsWithoutRef<typeof Primitive.input>;
interface SliderBubbleInputProps extends Omit<PrimitiveInputProps, 'value'> {
}
declare const SliderBubbleInput: React.ForwardRefExoticComponent<SliderBubbleInputProps & React.RefAttributes<HTMLInputElement>>;
export { createSliderScope, Slider, SliderTrack, SliderRange, SliderThumb, SliderThumbProvider, SliderThumbTrigger, SliderBubbleInput, Slider as Root, SliderTrack as Track, SliderRange as Range, SliderThumb as Thumb, SliderThumbProvider as ThumbProvider, SliderThumbTrigger as ThumbTrigger, SliderBubbleInput as BubbleInput, };
export type { SliderProps, SliderTrackProps, SliderRangeProps, SliderThumbProps, SliderThumbProviderProps, SliderThumbTriggerProps, SliderBubbleInputProps, };
//# sourceMappingURL=slider.d.mts.map