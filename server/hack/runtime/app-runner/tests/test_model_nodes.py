from graphon.dsl.node_factory import SUPPORTED_DEFAULT_FACTORY_NODE_TYPES
from graphon.enums import BuiltinNodeTypes


def test_graphon_supports_model_nodes() -> None:
    assert {
        BuiltinNodeTypes.QUESTION_CLASSIFIER,
        BuiltinNodeTypes.PARAMETER_EXTRACTOR,
    } <= SUPPORTED_DEFAULT_FACTORY_NODE_TYPES
