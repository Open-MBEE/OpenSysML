function record = decodeSymbol(answer)
%DECODESYMBOL Keep the symbol and the documents omitted from its read.

    record = answer;
    if isfield(answer, 'symbol')
        record = answer.symbol;
        record.excludedDocuments = opensysml.internal.decodeExcludedDocuments(answer);
    end
end
