import { Title } from '@solidjs/meta';
import type { RouteDefinition } from '@solidjs/router';
import { httpStatus } from '@solidjs/web';

export const route = {
  preload: () => httpStatus(404),
} satisfies RouteDefinition;

export default function NotFound() {
  return (
    <section class="panel not-found">
      <Title>Not found · bonsai</Title>
      <p class="eyebrow num">404</p>
      <h1>Page not found</h1>
      <p class="muted">
        This branch hasn't grown yet. Check the address, or head back home.
      </p>
      <div class="cta">
        <a class="button button-primary" href="/">
          Go home
        </a>
        <a class="button" href="/rankings">
          View rankings
        </a>
      </div>
    </section>
  );
}
