import { useLayoutEffect, useRef, useState } from 'react';
import { Select } from '@protohub/ui';
import type { Run } from '../types';
import { SlideContactSheet } from './SlideContactSheet';

export function AggregateComparison({
  runs,
  synced,
  mobile = false,
  options,
  onVersion,
  onActive,
  onSelect,
}: {
  runs: [Run, Run];
  synced: boolean;
  mobile?: boolean;
  options: { value: string; label: string }[];
  onVersion: [(id: string) => void, (id: string) => void];
  onActive: (side: number) => void;
  onSelect: (side: number, index: number) => void;
}) {
  const panes = useRef<(HTMLDivElement | null)[]>([null, null]);
  const active = useRef(0);
  const expected = useRef<(number | null)[]>([null, null]);
  const [height, setHeight] = useState(0);

  const align = (side: number) => {
    const source = panes.current[side],
      target = panes.current[1 - side];
    if (!source || !target) return;
    const value = Math.min(source.scrollTop, Math.max(0, target.scrollHeight - target.clientHeight));
    if (Math.abs(target.scrollTop - value) < 1) return;
    expected.current[1 - side] = value;
    target.scrollTop = value;
  };

  useLayoutEffect(() => {
    const sheets = panes.current.map(p => p?.querySelector('.slide-contact-sheet')).filter((el): el is Element => !!el);
    const measure = () => setHeight(Math.max(0, ...sheets.map(el => el.getBoundingClientRect().height)));
    const observer = new ResizeObserver(measure);
    sheets.forEach(el => observer.observe(el));
    measure();
    return () => observer.disconnect();
  }, [mobile]);

  useLayoutEffect(() => {
    if (synced) align(active.current);
  }, [synced, height]);

  const activate = (side: number) => {
    active.current = side;
    onActive(side);
  };

  return (
    <div className={`aggregate-comparison-scroll ${mobile ? 'is-mobile' : ''}`}>
      <div className="aggregate-comparison-grid">
        {runs.map((run, side) => (
          <div className="aggregate-column" key={side}>
            <div className="aggregate-version">
              <span className="ab-tag subtle">{side === 0 ? 'A' : 'B'}</span>
              <Select variant="ghost" ariaLabel={side ? '右侧版本' : '左侧版本'} value={run.id} options={options} dropdownMinWidth={280} onValueChange={onVersion[side]}/>
            </div>
            <div
              className="aggregate-deck-scroll"
              ref={el => {
                panes.current[side] = el;
              }}
              tabIndex={0}
              aria-label={`${side ? '右侧' : '左侧'} 产物滚动区`}
              onWheel={() => activate(side)}
              onPointerDown={() => activate(side)}
              onFocus={() => activate(side)}
              onScroll={event => {
                const requested = expected.current[side];
                expected.current[side] = null;
                if (requested !== null && Math.abs(event.currentTarget.scrollTop - requested) < 1) return;
                activate(side);
                if (synced) align(side);
              }}
            >
              <div className="aggregate-deck-content" style={{ minHeight: synced ? height : undefined }}>
                <SlideContactSheet pages={run.pages ?? []} label={`${side ? '右侧' : '左侧'} ${run.label}`} onSelect={index => onSelect(side, index)}/>
              </div>
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}
