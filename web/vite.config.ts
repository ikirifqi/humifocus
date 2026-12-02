import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vite';

export default defineConfig({
	plugins: [
		sveltekit({
			compilerOptions: {
				// Force runes mode for the project, except for libraries. Can be removed in svelte 6.
				runes: ({ filename }) =>
					filename.split(/[/\\]/).includes('node_modules') ? undefined : true
			},
			// Emit `index.html` as the SPA fallback. The static handler in internal/web
			// serves it for unknown GET paths outside /api/ so client-side routing works.
			adapter: adapter({ fallback: 'index.html', strict: true }),
			paths: { relative: false }
		})
	],
	server: {
		proxy: {
			'/api': { target: 'http://127.0.0.1:8080' }
		}
	}
});
