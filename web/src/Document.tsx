import type { ParentProps } from 'solid-js';
import { HydrationScript } from '@solidjs/web';

export default function Document(props: ParentProps) {
  return (
    <html lang="en">
      <head>
        <meta charset="utf-8" />
        <meta name="viewport" content="width=device-width, initial-scale=1" />
        <meta name="color-scheme" content="dark" />
        <meta name="theme-color" content="#0f1513" />
        <meta
          name="description"
          content="bonsai — a private osu! server with rankings, scores and replays."
        />
        <link rel="icon" href="/favicon.ico" />
        <title>bonsai</title>
        <HydrationScript />
      </head>
      <body>{props.children}</body>
    </html>
  );
}
