<script lang="ts">
	import '../app.css';
	import '@fontsource/ibm-plex-mono/200.css';
	import '@fontsource/ibm-plex-mono/300.css';
	import '@fontsource/ibm-plex-mono/400.css';
	import '@fontsource-variable/manrope';
	import favicon from '#lib/assets/favicon.svg';
	import { app } from '#lib/app.svelte.js';
	import SignIn from '#lib/components/SignIn.svelte';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();

	$effect(() => {
		if (app.theme === 'system') delete document.documentElement.dataset.theme;
		else document.documentElement.dataset.theme = app.theme;
	});

	// Safari ignores `user-scalable=no` and `touch-action` for pinches, so cancel its gestures.
	$effect(() => {
		const cancel = (ev: Event) => ev.preventDefault();
		document.addEventListener('gesturestart', cancel);
		return () => document.removeEventListener('gesturestart', cancel);
	});
</script>

<svelte:head>
	<title>HumiFocus</title>
	<link rel="icon" href={favicon} />
</svelte:head>

{#if !app.ready}
	<!-- Render nothing until Firebase restores the session, so the sign-in screen never flashes. -->
{:else if app.user}
	{@render children()}
{:else}
	<SignIn />
{/if}
