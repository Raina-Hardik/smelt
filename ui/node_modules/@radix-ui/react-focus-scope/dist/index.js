"use strict";
"use client";
var __create = Object.create;
var __defProp = Object.defineProperty;
var __getOwnPropDesc = Object.getOwnPropertyDescriptor;
var __getOwnPropNames = Object.getOwnPropertyNames;
var __getProtoOf = Object.getPrototypeOf;
var __hasOwnProp = Object.prototype.hasOwnProperty;
var __name = (target, value) => __defProp(target, "name", { value, configurable: true });
var __export = (target, all) => {
  for (var name in all)
    __defProp(target, name, { get: all[name], enumerable: true });
};
var __copyProps = (to, from, except, desc) => {
  if (from && typeof from === "object" || typeof from === "function") {
    for (let key of __getOwnPropNames(from))
      if (!__hasOwnProp.call(to, key) && key !== except)
        __defProp(to, key, { get: () => from[key], enumerable: !(desc = __getOwnPropDesc(from, key)) || desc.enumerable });
  }
  return to;
};
var __toESM = (mod, isNodeMode, target) => (target = mod != null ? __create(__getProtoOf(mod)) : {}, __copyProps(
  // If the importer is in node compatibility mode or this is not an ESM
  // file that has been converted to a CommonJS file using a Babel-
  // compatible transform (i.e. "__esModule" has not been set), then set
  // "default" to the CommonJS "module.exports" for node compatibility.
  isNodeMode || !mod || !mod.__esModule ? __defProp(target, "default", { value: mod, enumerable: true }) : target,
  mod
));
var __toCommonJS = (mod) => __copyProps(__defProp({}, "__esModule", { value: true }), mod);

// src/index.ts
var index_exports = {};
__export(index_exports, {
  FocusScope: () => FocusScope,
  FocusScopeBranchProvider: () => FocusScopeBranchProvider,
  Root: () => FocusScope,
  useFocusScopeBranch: () => useFocusScopeBranch,
  useFocusScopeBranchRegistry: () => useFocusScopeBranchRegistry
});
module.exports = __toCommonJS(index_exports);

// src/focus-scope.tsx
var React = __toESM(require("react"));
var import_react_compose_refs = require("@radix-ui/react-compose-refs");
var import_react_primitive = require("@radix-ui/react-primitive");
var import_react_use_callback_ref = require("@radix-ui/react-use-callback-ref");
var import_jsx_runtime = require("react/jsx-runtime");
var AUTOFOCUS_ON_MOUNT = "focusScope.autoFocusOnMount";
var AUTOFOCUS_ON_UNMOUNT = "focusScope.autoFocusOnUnmount";
var EVENT_OPTIONS = { bubbles: false, cancelable: true };
var ParentFocusScopeContext = React.createContext(null);
ParentFocusScopeContext.displayName = "ParentFocusScopeContext";
var FocusScope = /* @__PURE__ */ React.forwardRef(
  /* @__PURE__ */ __name(function FocusScope2(props, forwardedRef) {
    const {
      loop = false,
      trapped = false,
      branches,
      onMountAutoFocus: onMountAutoFocusProp,
      onUnmountAutoFocus: onUnmountAutoFocusProp,
      ...scopeProps
    } = props;
    const [container, setContainer] = React.useState(null);
    const onMountAutoFocus = (0, import_react_use_callback_ref.useCallbackRef)(onMountAutoFocusProp);
    const onUnmountAutoFocus = (0, import_react_use_callback_ref.useCallbackRef)(onUnmountAutoFocusProp);
    const lastFocusedElementRef = React.useRef(null);
    const composedRefs = (0, import_react_compose_refs.useComposedRefs)(forwardedRef, setContainer);
    const branchesRef = React.useRef(branches);
    React.useEffect(() => {
      branchesRef.current = branches;
    });
    const isTargetInScope = React.useCallback(
      (target) => {
        if (!target) {
          return false;
        }
        if (container?.contains(target)) {
          return true;
        }
        const branches2 = branchesRef.current;
        if (!branches2) {
          return false;
        }
        return branches2.some((branch) => branch.contains(target));
      },
      [container]
    );
    const focusScope = React.useRef({
      paused: false,
      pause() {
        this.paused = true;
      },
      resume() {
        this.paused = false;
      }
    }).current;
    const parentMountState = React.useContext(ParentFocusScopeContext);
    const mountState = React.useRef({
      isMounted: false,
      pendingNestedMounts: /* @__PURE__ */ new Set()
    }).current;
    React.useEffect(() => {
      if (!trapped) {
        return;
      }
      let isRestoringFocus = false;
      function restoreFocus() {
        if (isRestoringFocus) {
          return;
        }
        isRestoringFocus = true;
        try {
          focus(lastFocusedElementRef.current, { select: true });
        } finally {
          isRestoringFocus = false;
        }
      }
      __name(restoreFocus, "restoreFocus");
      function handleFocusIn(event) {
        if (focusScope.paused || !container) {
          return;
        }
        const target = event.target;
        if (isTargetInScope(target)) {
          lastFocusedElementRef.current = target;
        } else {
          restoreFocus();
        }
      }
      __name(handleFocusIn, "handleFocusIn");
      function handleFocusOut(event) {
        if (focusScope.paused || !container) {
          return;
        }
        const relatedTarget = event.relatedTarget;
        if (relatedTarget === null) {
          return;
        }
        if (!isTargetInScope(relatedTarget)) {
          restoreFocus();
        }
      }
      __name(handleFocusOut, "handleFocusOut");
      function handleMutations(mutations) {
        const focusedElement = document.activeElement;
        if (focusedElement !== document.body) {
          return;
        }
        if (isTargetInScope(lastFocusedElementRef.current)) {
          return;
        }
        for (const mutation of mutations) {
          if (mutation.removedNodes.length > 0) {
            focus(container);
            return;
          }
        }
      }
      __name(handleMutations, "handleMutations");
      document.addEventListener("focusin", handleFocusIn);
      document.addEventListener("focusout", handleFocusOut);
      const mutationObserver = new MutationObserver(handleMutations);
      if (container) {
        mutationObserver.observe(container, { childList: true, subtree: true });
      }
      return () => {
        document.removeEventListener("focusin", handleFocusIn);
        document.removeEventListener("focusout", handleFocusOut);
        mutationObserver.disconnect();
      };
    }, [trapped, container, focusScope.paused, isTargetInScope]);
    React.useEffect(() => {
      let unmount;
      function mount(parentMount) {
        const focusedElementBeforeMount = parentMount ? parentMount.focusedElementBeforeMount : document.activeElement;
        if (container) {
          unmount = mountFocusScope(container, focusedElementBeforeMount, Boolean(parentMount));
        }
        mountState.isMounted = true;
        for (const mountNestedScope of mountState.pendingNestedMounts) {
          mountNestedScope({ focusedElementBeforeMount });
        }
        mountState.pendingNestedMounts.clear();
      }
      __name(mount, "mount");
      function mountFocusScope(container2, focusedElementBeforeMount, isMountingWithParent) {
        focusScopesStack.add(focusScope);
        const focusedElement = document.activeElement;
        const hasFocusedCandidate = container2.contains(focusedElementBeforeMount);
        const previouslyFocusedElement = container2.contains(focusedElement) ? focusedElementBeforeMount : focusedElement;
        if (!hasFocusedCandidate) {
          const mountEvent = new CustomEvent(AUTOFOCUS_ON_MOUNT, EVENT_OPTIONS);
          container2.addEventListener(AUTOFOCUS_ON_MOUNT, onMountAutoFocus);
          container2.dispatchEvent(mountEvent);
          if (!mountEvent.defaultPrevented) {
            focusFirst(removeLinks(getTabbableCandidates(container2)), { select: true });
            if (document.activeElement === focusedElement && !container2.contains(focusedElement)) {
              focus(container2);
            }
          }
        }
        const ownerDocument = container2.ownerDocument;
        let stopWaitingForFocus;
        if (isMountingWithParent && !isTargetInScope(ownerDocument.activeElement)) {
          focusScopesStack.remove(focusScope);
          focusScope.pause();
          const activate = /* @__PURE__ */ __name(() => {
            stopWaitingForFocus?.();
            focusScope.resume();
            focusScopesStack.add(focusScope);
          }, "activate");
          const handleFocusOut = /* @__PURE__ */ __name((event) => {
            if (isTargetInScope(event.relatedTarget)) {
              activate();
            }
          }, "handleFocusOut");
          const handleFocusIn = /* @__PURE__ */ __name((event) => {
            if (isTargetInScope(event.target)) {
              activate();
            }
          }, "handleFocusIn");
          ownerDocument.addEventListener("focusout", handleFocusOut, { capture: true });
          ownerDocument.addEventListener("focusin", handleFocusIn, { capture: true });
          stopWaitingForFocus = /* @__PURE__ */ __name(() => {
            ownerDocument.removeEventListener("focusout", handleFocusOut, { capture: true });
            ownerDocument.removeEventListener("focusin", handleFocusIn, { capture: true });
            stopWaitingForFocus = void 0;
          }, "stopWaitingForFocus");
        }
        return () => {
          stopWaitingForFocus?.();
          container2.removeEventListener(AUTOFOCUS_ON_MOUNT, onMountAutoFocus);
          const UnmountEvent = CustomEvent;
          setTimeout(() => {
            const unmountEvent = new UnmountEvent(AUTOFOCUS_ON_UNMOUNT, EVENT_OPTIONS);
            container2.addEventListener(AUTOFOCUS_ON_UNMOUNT, onUnmountAutoFocus);
            container2.dispatchEvent(unmountEvent);
            if (!unmountEvent.defaultPrevented) {
              focus(previouslyFocusedElement ?? ownerDocument.body, { select: true });
            }
            container2.removeEventListener(AUTOFOCUS_ON_UNMOUNT, onUnmountAutoFocus);
            focusScopesStack.remove(focusScope);
          }, 0);
        };
      }
      __name(mountFocusScope, "mountFocusScope");
      if (parentMountState && !parentMountState.isMounted) {
        parentMountState.pendingNestedMounts.add(mount);
      } else {
        mount();
      }
      return () => {
        parentMountState?.pendingNestedMounts.delete(mount);
        mountState.isMounted = false;
        unmount?.();
      };
    }, [
      container,
      onMountAutoFocus,
      onUnmountAutoFocus,
      focusScope,
      mountState,
      parentMountState,
      isTargetInScope
    ]);
    const handleKeyDown = React.useCallback(
      (event) => {
        if (!loop && !trapped) return;
        if (focusScope.paused) return;
        if (event.nativeEvent.isComposing || event.keyCode === 229) {
          return;
        }
        const isTabKey = event.key === "Tab" && !event.altKey && !event.ctrlKey && !event.metaKey;
        const focusedElement = document.activeElement;
        if (isTabKey && focusedElement) {
          const container2 = event.currentTarget;
          const [first, last] = getTabbableEdges(container2);
          const hasTabbableElementsInside = first && last;
          if (!hasTabbableElementsInside) {
            if (focusedElement === container2) event.preventDefault();
          } else {
            if (!event.shiftKey && focusedElement === last) {
              event.preventDefault();
              if (loop) focus(first, { select: true });
            } else if (event.shiftKey && focusedElement === first) {
              event.preventDefault();
              if (loop) focus(last, { select: true });
            }
          }
        }
      },
      [loop, trapped, focusScope.paused]
    );
    return /* @__PURE__ */ (0, import_jsx_runtime.jsx)(ParentFocusScopeContext.Provider, { value: mountState, children: /* @__PURE__ */ (0, import_jsx_runtime.jsx)(import_react_primitive.Primitive.div, { tabIndex: -1, ...scopeProps, ref: composedRefs, onKeyDown: handleKeyDown }) });
  }, "FocusScope")
);
var FocusScopeBranchContext = React.createContext(null);
function FocusScopeBranchProvider({ registry, children }) {
  if (!registry) {
    return children;
  }
  return /* @__PURE__ */ (0, import_jsx_runtime.jsx)(FocusScopeBranchContext.Provider, { value: registry, children });
}
__name(FocusScopeBranchProvider, "FocusScopeBranchProvider");
function useFocusScopeBranchRegistry() {
  const [nodes, setNodes] = React.useState([]);
  const registry = React.useMemo(
    () => ({
      add: /* @__PURE__ */ __name((node) => setNodes((prev) => prev.includes(node) ? prev : [...prev, node]), "add"),
      remove: /* @__PURE__ */ __name((node) => setNodes((prev) => prev.filter((current) => current !== node)), "remove")
    }),
    []
  );
  return { nodes, registry };
}
__name(useFocusScopeBranchRegistry, "useFocusScopeBranchRegistry");
function useFocusScopeBranch(node) {
  const registry = React.useContext(FocusScopeBranchContext);
  React.useEffect(() => {
    if (!node || !registry) return;
    registry.add(node);
    return () => registry.remove(node);
  }, [node, registry]);
}
__name(useFocusScopeBranch, "useFocusScopeBranch");
function focusFirst(candidates, { select = false } = {}) {
  const previouslyFocusedElement = document.activeElement;
  for (const candidate of candidates) {
    focus(candidate, { select });
    if (document.activeElement !== previouslyFocusedElement) return;
  }
}
__name(focusFirst, "focusFirst");
function getTabbableEdges(container) {
  const candidates = getTabbableCandidates(container);
  const first = findVisible(candidates, container);
  const last = findVisible(candidates.reverse(), container);
  return [first, last];
}
__name(getTabbableEdges, "getTabbableEdges");
function getTabbableCandidates(container) {
  const nodes = [];
  const document2 = container.ownerDocument;
  const walker = document2.createTreeWalker(container, NodeFilter.SHOW_ELEMENT, {
    acceptNode: /* @__PURE__ */ __name((node) => {
      const isHiddenInput = node.tagName === "INPUT" && node.type === "hidden";
      if (node.disabled || node.hidden || isHiddenInput) {
        return NodeFilter.FILTER_SKIP;
      }
      return node.tabIndex >= 0 ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_SKIP;
    }, "acceptNode")
  });
  while (walker.nextNode()) {
    nodes.push(walker.currentNode);
  }
  return nodes;
}
__name(getTabbableCandidates, "getTabbableCandidates");
function findVisible(elements, container) {
  const canUseCheckVisibility = typeof container.checkVisibility === "function" && container.checkVisibility({ checkVisibilityCSS: true });
  for (const element of elements) {
    const hidden = canUseCheckVisibility ? !element.checkVisibility({ checkVisibilityCSS: true }) : isHidden(element, { upTo: container });
    if (!hidden) {
      return element;
    }
  }
}
__name(findVisible, "findVisible");
function isHidden(node, { upTo }) {
  if (getComputedStyle(node).visibility === "hidden") return true;
  while (node) {
    if (upTo !== void 0 && node === upTo) return false;
    if (getComputedStyle(node).display === "none") return true;
    node = node.parentElement;
  }
  return false;
}
__name(isHidden, "isHidden");
function isSelectableInput(element) {
  return element.tagName === "INPUT" && typeof element.select === "function";
}
__name(isSelectableInput, "isSelectableInput");
function focus(element, { select = false } = {}) {
  if (element && element.focus) {
    const ownerDocument = element.ownerDocument ?? document;
    const previouslyFocusedElement = ownerDocument.activeElement;
    element.focus({ preventScroll: true });
    if (element !== previouslyFocusedElement && isSelectableInput(element) && select)
      element.select();
  }
}
__name(focus, "focus");
var focusScopesStack = createFocusScopesStack();
function createFocusScopesStack() {
  let stack = [];
  return {
    add(focusScope) {
      const activeFocusScope = stack[0];
      if (focusScope !== activeFocusScope) {
        activeFocusScope?.pause();
      }
      stack = arrayRemove(stack, focusScope);
      stack.unshift(focusScope);
    },
    remove(focusScope) {
      stack = arrayRemove(stack, focusScope);
      stack[0]?.resume();
    }
  };
}
__name(createFocusScopesStack, "createFocusScopesStack");
function arrayRemove(array, item) {
  const updatedArray = [...array];
  const index = updatedArray.indexOf(item);
  if (index !== -1) {
    updatedArray.splice(index, 1);
  }
  return updatedArray;
}
__name(arrayRemove, "arrayRemove");
function removeLinks(items) {
  return items.filter((item) => item.tagName !== "A");
}
__name(removeLinks, "removeLinks");
//# sourceMappingURL=index.js.map
