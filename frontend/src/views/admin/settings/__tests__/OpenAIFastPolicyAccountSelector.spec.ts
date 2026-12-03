import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import OpenAIFastPolicyAccountSelector from "../OpenAIFastPolicyAccountSelector.vue";

const { list, getById } = vi.hoisted(() => ({ list: vi.fn(), getById: vi.fn() }));
vi.mock("@/api/admin", () => ({ adminAPI: { accounts: { list, getById } } }));
vi.mock("vue-i18n", () => ({
  useI18n: () => ({
    t: (key: string, params?: { id: number }) => params ? `Account #${params.id}` : key,
  }),
}));

describe("OpenAIFastPolicyAccountSelector", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    list.mockReset();
    getById.mockReset();
  });

  afterEach(() => vi.useRealTimers());

  it("loads OpenAI accounts, debounces searches, and adds the selected account", async () => {
    list.mockResolvedValueOnce({ items: [] }).mockResolvedValueOnce({
      items: [{ id: 42, name: "Fast account", type: "apikey" }],
    });
    const wrapper = mount(OpenAIFastPolicyAccountSelector, {
      props: { modelValue: [] },
      global: { stubs: { Icon: true } },
    });
    const search = wrapper.get("input");
    await search.trigger("focus");
    expect(wrapper.get('[role="status"]').text()).toBe("common.loading");
    await vi.advanceTimersByTimeAsync(0);
    expect(list).toHaveBeenCalledWith(1, 20, { platform: "openai", lite: "true", search: undefined }, expect.anything());
    expect(wrapper.text()).toContain("accountListEmpty");
    await search.setValue("fas");
    await search.setValue("fast");
    await vi.advanceTimersByTimeAsync(299);
    expect(list).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(list).toHaveBeenLastCalledWith(1, 20, { platform: "openai", lite: "true", search: "fast" }, expect.anything());
    expect(wrapper.get("button").text()).toContain("Fast account");
    expect(wrapper.get("button").text()).toContain("#42");
    await wrapper.get("button").trigger("click");
    expect(wrapper.emitted("update:modelValue")).toEqual([[[42]]]);
    wrapper.unmount();
  });

  it("keeps unavailable historical IDs visible and removable", async () => {
    getById.mockResolvedValueOnce({ id: 3, name: "Existing", type: "oauth" })
      .mockRejectedValueOnce(new Error("deleted"));
    const wrapper = mount(OpenAIFastPolicyAccountSelector, {
      props: { modelValue: [3, 123] },
      global: { stubs: { Icon: true } },
    });
    await flushPromises();
    expect(wrapper.text()).toContain("Existing");
    expect(wrapper.text()).toContain("Account #123");
    await wrapper.get('button[aria-label$="Account #123"]').trigger("click");
    expect(wrapper.emitted("update:modelValue")).toEqual([[[3]]]);
    wrapper.unmount();
  });

  it("distinguishes a failed lookup from a search with no matches", async () => {
    list.mockRejectedValueOnce(new Error("network")).mockResolvedValueOnce({ items: [] });
    const wrapper = mount(OpenAIFastPolicyAccountSelector, {
      props: { modelValue: [] },
      global: { stubs: { Icon: true } },
    });
    const search = wrapper.get("input");
    await search.setValue("missing");
    await vi.advanceTimersByTimeAsync(300);
    expect(wrapper.text()).toContain("accountSearchError");
    await search.trigger("focus");
    await vi.advanceTimersByTimeAsync(0);
    expect(wrapper.text()).toContain("accountSearchEmpty");
    wrapper.unmount();
  });
});
