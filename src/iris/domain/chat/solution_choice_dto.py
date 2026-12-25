"""Wire type binding an offer of the solution workflow to the exercise it was made for."""

from typing import Literal

from pydantic import BaseModel, ConfigDict, Field

SolutionChoice = Literal["TRY_MYSELF", "SHOW_SOLUTION", "SUMMARIZE", "SKIP_SUMMARY"]


class SolutionOfferDTO(BaseModel):
    model_config = ConfigDict(populate_by_name=True)

    type: Literal["solution-offer"] = "solution-offer"
    chat_mode: str = Field(alias="chatMode")
    entity_id: int = Field(alias="entityId")
    # The buttons, in order; Artemis accepts only these choices for the offer.
    choices: list[SolutionChoice]
    reflected_solution_message_id: int | None = Field(
        alias="reflectedSolutionMessageId", default=None
    )


RequestStatus = Literal["DETECTED", "NOT_DETECTED", "FAILED", "NOT_CONFIGURED"]


class SolutionRequestDTO(BaseModel):
    """Result of checking a study message for a solution request. Never includes the group."""

    type: Literal["solution-request"] = "solution-request"
    chat_mode: str = Field(alias="chatMode")
    entity_id: int = Field(alias="entityId")
    status: RequestStatus
