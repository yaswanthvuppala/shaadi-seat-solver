import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { ReportModal } from "@/components/ReportModal";

describe("ReportModal", () => {
  it("validates required coordinate, category, and description fields before submitting", async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn();

    const { rerender } = render(
      <ReportModal
        isOpen={true}
        coordinate={null}
        submitting={false}
        serverError={null}
        onClose={vi.fn()}
        onSubmit={onSubmit}
      />
    );

    // Missing coordinate
    await user.click(screen.getByRole("button", { name: "Submit Report" }));
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Please click a valid location on the map first."
    );
    expect(onSubmit).not.toHaveBeenCalled();

    // Provide coordinate, missing category
    rerender(
      <ReportModal
        isOpen={true}
        coordinate={{ lat: 17.448, lng: 78.39 }}
        submitting={false}
        serverError={null}
        onClose={vi.fn()}
        onSubmit={onSubmit}
      />
    );
    await user.click(screen.getByRole("button", { name: "Submit Report" }));
    expect(screen.getByRole("alert")).toHaveTextContent("Please select a hazard category.");
    expect(onSubmit).not.toHaveBeenCalled();

    // Select category, empty description
    await user.selectOptions(screen.getByLabelText("Hazard Category"), "waterlogging");
    await user.click(screen.getByRole("button", { name: "Submit Report" }));
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Please enter a short hazard description."
    );
    expect(onSubmit).not.toHaveBeenCalled();

    // Over 500 characters description
    const tooLong = "x".repeat(501);
    fireEvent.change(screen.getByLabelText("Description"), {
      target: { value: tooLong },
    });
    await user.click(screen.getByRole("button", { name: "Submit Report" }));
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Description must be at most 500 characters."
    );
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it("submits valid community report payload", async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn().mockResolvedValue(undefined);

    render(
      <ReportModal
        isOpen={true}
        coordinate={{ lat: 17.448, lng: 78.39 }}
        submitting={false}
        serverError={null}
        onClose={vi.fn()}
        onSubmit={onSubmit}
      />
    );

    await user.selectOptions(screen.getByLabelText("Hazard Category"), "waterlogging");
    await user.selectOptions(screen.getByLabelText("Severity"), "4");
    await user.type(
      screen.getByLabelText("Description"),
      "Standing water blocking pedestrian lane."
    );
    await user.click(screen.getByRole("button", { name: "Submit Report" }));

    expect(onSubmit).toHaveBeenCalledTimes(1);
    expect(onSubmit).toHaveBeenCalledWith({
      category: "waterlogging",
      severity: 4,
      lat: 17.448,
      lng: 78.39,
      description: "Standing water blocking pedestrian lane.",
    });
  });
});
