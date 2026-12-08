window.__ModuleLoader__.load({
  id: 'dsh-image-compare-layout',
  factory: () => {
    const inject = ['uiConversation'];

    function isImageCompareResult(node) {
      const result = node?.data?.root;
      const app = result?.meta?.mcpApp;
      return node?.kind === 'tool-call' && result?.kind === 'tool-result' && !result.isError
        && app?.serverName === 'image_compare' && app.rawToolName === 'compare_images'
        && typeof app.resourceUri === 'string' && app.resourceUri.startsWith('ui://image-compare/');
    }

    function apply(ctx) {
      const events = ctx.uiConversation.events;
      return ctx.effect(() => {
        let restore;
        function attach() {
          const tool = events.entries().find((definition) => definition.kind === 'tool-call' && definition.target === 'chat');
          if (tool === restore?.tool) return;
          restore?.dispose();
          restore = undefined;
          if (typeof tool?.buildViewNode !== 'function') return;

          // DSH 0.2.3-alpha.4 has no per-tool placement option. Decorate
          // its existing projection so the original tool view and state are reused.
          const original = tool.buildViewNode;
          function buildViewNode(context) {
            const node = original.call(this, context);
            return isImageCompareResult(node) && node.groupTree !== 'turn'
              ? { ...node, groupTree: 'turn' }
              : node;
          }
          tool.buildViewNode = buildViewNode;
          restore = {
            tool,
            dispose() {
              if (tool.buildViewNode === buildViewNode) tool.buildViewNode = original;
            }
          };
        }
        const unsubscribe = events.subscribe(attach);
        attach();
        return () => {
          unsubscribe();
          restore?.dispose();
        };
      }, 'Place the Image Compare card outside the DSH process log');
    }

    return { inject, apply };
  }
});
