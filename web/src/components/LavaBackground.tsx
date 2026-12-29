import { useEffect, useRef } from "react";
import { startLava } from "../lib/lava";

interface LavaBackgroundProps {
  /** Hold still, e.g. while someone is editing in the janitor view */
  paused: boolean;
}

/**
 * Dithered lava lamp behind the page. Browsers that can't run it keep the CSS
 * gradient (.knok-gradient-bg), which is hidden only while this is drawing.
 */
export function LavaBackground({ paused }: LavaBackgroundProps) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const lavaRef = useRef<ReturnType<typeof startLava>>(null);

  useEffect(() => {
    if (!canvasRef.current) return;
    const lava = startLava(canvasRef.current, (running) =>
      document.documentElement.classList.toggle("lava-on", running)
    );
    lavaRef.current = lava;
    return () => {
      lava?.stop();
      lavaRef.current = null;
    };
  }, []);

  useEffect(() => {
    lavaRef.current?.setPaused(paused);
  }, [paused]);

  return (
    <div aria-hidden="true" className="lava-bg">
      <canvas ref={canvasRef} />
    </div>
  );
}
